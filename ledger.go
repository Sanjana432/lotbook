package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
)

const (
	maxEvents = 512
	maxBytes  = 256 << 10
	maxUnits  = 100_000
	maxCents  = 100_000_000
)

type Event struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Asset      string `json:"asset,omitempty"`
	Quantity   int64  `json:"quantity,omitempty"`
	PriceCents int64  `json:"priceCents,omitempty"`
	FeeCents   int64  `json:"feeCents,omitempty"`
	Target     string `json:"target,omitempty"`
}

type Book struct {
	Events []Event `json:"events"`
}

type Lot struct {
	ID         string `json:"id"`
	Asset      string `json:"asset"`
	Remaining  int64  `json:"quantity"`
	BasisCents int64  `json:"basisCents"`
	original   int64
	basis      int64
}

type Allocation struct {
	Lot        string `json:"lot"`
	Quantity   int64  `json:"quantity"`
	BasisCents int64  `json:"basisCents"`
}

type Sale struct {
	ID            string       `json:"id"`
	Asset         string       `json:"asset"`
	Quantity      int64        `json:"quantity"`
	ProceedsCents int64        `json:"proceedsCents"`
	BasisCents    int64        `json:"basisCents"`
	RealizedCents int64        `json:"realizedCents"`
	Allocations   []Allocation `json:"allocations"`
}

type Report struct {
	Events               []Event `json:"events"`
	Corrections          []Event `json:"corrections"`
	Sales                []Sale  `json:"sales"`
	OpenLots             []Lot   `json:"openLots"`
	AcquiredBasisCents   int64   `json:"acquiredBasisCents"`
	RemainingBasisCents  int64   `json:"remainingBasisCents"`
	RecognizedBasisCents int64   `json:"recognizedBasisCents"`
	RealizedCents        int64   `json:"realizedCents"`
}

var identifier = regexp.MustCompile("^[a-zA-Z0-9_-]{1,24}$")
var ticker = regexp.MustCompile("^[A-Z][A-Z0-9.]{0,11}$")

func decodeBook(reader io.Reader) (Book, error) {
	var book Book
	body, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return book, err
	}
	if len(body) > maxBytes {
		return book, errors.New("ledger must fit within 256 KiB")
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&book); err != nil {
		return book, fmt.Errorf("invalid ledger JSON: %w", err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return book, errors.New("expected one ledger object")
	}
	return book, nil
}

func monetaryFieldsValid(event Event) bool {
	return event.Quantity >= 1 && event.Quantity <= maxUnits &&
		event.PriceCents >= 1 && event.PriceCents <= maxCents &&
		event.FeeCents >= 0 && event.FeeCents <= maxCents
}

func revise(book Book) ([]Event, []Event, error) {
	if len(book.Events) == 0 || len(book.Events) > maxEvents {
		return nil, nil, errors.New("provide 1 to 512 ledger events")
	}
	entries := make([]Event, 0, len(book.Events))
	corrections := make([]Event, 0)
	ids := make(map[string]bool)
	trades := make(map[string]int)
	voided := make(map[string]bool)
	for _, event := range book.Events {
		if !identifier.MatchString(event.ID) || ids[event.ID] {
			return nil, nil, fmt.Errorf("invalid or duplicate event ID %q", event.ID)
		}
		ids[event.ID] = true
		switch event.Kind {
		case "buy", "sell":
			if !ticker.MatchString(event.Asset) || event.Target != "" || !monetaryFieldsValid(event) {
				return nil, nil, fmt.Errorf("trade %s has an invalid symbol, quantity, price, or fee", event.ID)
			}
			trades[event.ID] = len(entries)
			entries = append(entries, event)
		case "correct", "void":
			index, found := trades[event.Target]
			if !found || voided[event.Target] || event.Asset != "" {
				return nil, nil, fmt.Errorf("adjustment %s must reference an earlier active trade", event.ID)
			}
			if event.Kind == "void" {
				if event.Quantity != 0 || event.PriceCents != 0 || event.FeeCents != 0 {
					return nil, nil, fmt.Errorf("void %s cannot carry replacement values", event.ID)
				}
				voided[event.Target] = true
			} else {
				if !monetaryFieldsValid(event) {
					return nil, nil, fmt.Errorf("correction %s needs a valid quantity, price, and fee", event.ID)
				}
				entries[index].Quantity = event.Quantity
				entries[index].PriceCents = event.PriceCents
				entries[index].FeeCents = event.FeeCents
			}
			corrections = append(corrections, event)
		default:
			return nil, nil, fmt.Errorf("event %s has an unknown kind", event.ID)
		}
	}
	effective := make([]Event, 0, len(entries))
	for _, trade := range entries {
		if !voided[trade.ID] {
			effective = append(effective, trade)
		}
	}
	return effective, corrections, nil
}

// Measure remaining basis against the original lot at every step so
// splitting a trade does not accumulate independent rounding differences.
func take(lot *Lot, quantity int64) Allocation {
	previous := lot.BasisCents
	lot.Remaining -= quantity
	lot.BasisCents = (lot.basis*lot.Remaining + lot.original/2) / lot.original
	return Allocation{Lot: lot.ID, Quantity: quantity, BasisCents: previous - lot.BasisCents}
}

func replay(book Book) (Report, error) {
	entries, corrections, err := revise(book)
	if err != nil {
		return Report{}, err
	}
	report := Report{Events: entries, Corrections: corrections, Sales: []Sale{}, OpenLots: []Lot{}}
	open := make(map[string][]*Lot)
	balances := make(map[string]int64)
	for _, trade := range entries {
		if trade.Kind == "buy" {
			basis := trade.Quantity*trade.PriceCents + trade.FeeCents
			lot := &Lot{ID: trade.ID, Asset: trade.Asset, Remaining: trade.Quantity, BasisCents: basis,
				original: trade.Quantity, basis: basis}
			open[trade.Asset] = append(open[trade.Asset], lot)
			balances[trade.Asset] += trade.Quantity
			report.AcquiredBasisCents += basis
			continue
		}
		if balances[trade.Asset] < trade.Quantity {
			return Report{}, fmt.Errorf("sale %s exceeds available %s units at that point in the ledger", trade.ID, trade.Asset)
		}
		proceeds := trade.Quantity*trade.PriceCents - trade.FeeCents
		if proceeds < 0 {
			return Report{}, fmt.Errorf("sale %s has fees greater than gross proceeds", trade.ID)
		}
		sale := Sale{ID: trade.ID, Asset: trade.Asset, Quantity: trade.Quantity, ProceedsCents: proceeds}
		queue := open[trade.Asset]
		for remaining := trade.Quantity; remaining > 0; {
			quantity := min(remaining, queue[0].Remaining)
			allocation := take(queue[0], quantity)
			sale.Allocations = append(sale.Allocations, allocation)
			sale.BasisCents += allocation.BasisCents
			remaining -= quantity
			if queue[0].Remaining == 0 {
				queue = queue[1:]
			}
		}
		open[trade.Asset] = queue
		balances[trade.Asset] -= trade.Quantity
		sale.RealizedCents = sale.ProceedsCents - sale.BasisCents
		report.Sales = append(report.Sales, sale)
		report.RecognizedBasisCents += sale.BasisCents
		report.RealizedCents += sale.RealizedCents
	}
	assets := make([]string, 0, len(open))
	for symbol := range open {
		assets = append(assets, symbol)
	}
	sort.Strings(assets)
	for _, symbol := range assets {
		for _, lot := range open[symbol] {
			report.OpenLots = append(report.OpenLots, *lot)
			report.RemainingBasisCents += lot.BasisCents
		}
	}
	return report, nil
}
