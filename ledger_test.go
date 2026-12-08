package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExampleCorrectionAndReconciliation(t *testing.T) {
	for version, gain := range map[string]int64{"original": 5285, "corrected": 4285} {
		book, _ := example(version)
		report, err := replay(book)
		if err != nil || report.RealizedCents != gain || report.RemainingBasisCents != 11035 {
			t.Fatalf("%s: %+v, %v", version, report, err)
		}
		allocation := report.Sales[0].Allocations
		if len(allocation) != 2 || allocation[0].Lot != "buy-1" || allocation[0].Quantity != 10 ||
			allocation[1].Lot != "buy-2" || allocation[1].Quantity != 2 || allocation[1].BasisCents != 3005 {
			t.Fatalf("unexpected lot allocation: %+v", allocation)
		}
		if report.AcquiredBasisCents != report.RecognizedBasisCents+report.RemainingBasisCents {
			t.Fatal("acquired basis did not reconcile")
		}
	}
}

func TestRoundingDoesNotDependOnSalePartition(t *testing.T) {
	a := Lot{Remaining: 3, BasisCents: 10, original: 3, basis: 10}
	b := a
	left, right := take(&a, 1), take(&a, 1)
	combined := take(&b, 2)
	if left.BasisCents+right.BasisCents != combined.BasisCents || a.BasisCents != b.BasisCents {
		t.Fatal("partial sales allocated different total basis")
	}
	if take(&a, 1).BasisCents+combined.BasisCents != 10 {
		t.Fatal("final sale left a rounding residual")
	}
}

func TestInvalidTradeAndCorrection(t *testing.T) {
	book, _ := example("original")
	book.Events = append(book.Events, Event{ID: "void-1", Kind: "void", Target: "buy-1"})
	if _, err := replay(book); err == nil || !strings.Contains(err.Error(), "exceeds available") {
		t.Fatalf("expected oversale rejection, got %v", err)
	}
	book.Events[len(book.Events)-1].Target = "future-buy"
	if _, err := replay(book); err == nil || !strings.Contains(err.Error(), "earlier active trade") {
		t.Fatalf("expected adjustment rejection, got %v", err)
	}
}

func TestCLIAndHTTPUseTheSameReplay(t *testing.T) {
	var output bytes.Buffer
	if err := run([]string{"demo", "corrected"}, &output); err != nil {
		t.Fatal(err)
	}
	var cli Report
	if err := json.Unmarshal(output.Bytes(), &cli); err != nil {
		t.Fatal(err)
	}
	book, _ := example("corrected")
	payload, _ := json.Marshal(book)
	writer := httptest.NewRecorder()
	handler().ServeHTTP(writer, httptest.NewRequest("POST", "/api/replay", bytes.NewReader(payload)))
	var api Report
	if err := json.Unmarshal(writer.Body.Bytes(), &api); err != nil || writer.Code != 200 ||
		api.RealizedCents != cli.RealizedCents || api.RemainingBasisCents != cli.RemainingBasisCents {
		t.Fatalf("HTTP and CLI do not match: %s, %v", writer.Body, err)
	}
}

func TestBadJSONRejected(t *testing.T) {
	for _, payload := range []string{
		`{"events":[],"typo":1}`,
		`{"events":[]} {}`,
		strings.Repeat(" ", maxBytes+1),
	} {
		if _, err := decodeBook(strings.NewReader(payload)); err == nil {
			t.Fatal("invalid payload accepted")
		}
	}
}
