package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strconv"
	"time"
)

//go:embed web/*
var assets embed.FS

func example(version string) (Book, error) {
	book := Book{Events: []Event{
		{ID: "buy-1", Kind: "buy", Asset: "ALFA", Quantity: 10, PriceCents: 1200, FeeCents: 50},
		{ID: "buy-2", Kind: "buy", Asset: "ALFA", Quantity: 8, PriceCents: 1500, FeeCents: 20},
		{ID: "buy-3", Kind: "buy", Asset: "BETA", Quantity: 4, PriceCents: 500, FeeCents: 20},
		{ID: "sale-1", Kind: "sell", Asset: "ALFA", Quantity: 12, PriceCents: 1700, FeeCents: 60},
	}}
	switch version {
	case "", "original":
	case "corrected":
		book.Events = append(book.Events, Event{ID: "fix-1", Kind: "correct", Target: "buy-1", Quantity: 10,
			PriceCents: 1300, FeeCents: 50})
	default:
		return Book{}, errors.New("choose original or corrected")
	}
	return book, nil
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}

func handler() http.Handler {
	web, err := fs.Sub(assets, "web")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(web))
	fail := func(writer http.ResponseWriter, status int, err error) {
		writeJSON(writer, status, map[string]string{"error": err.Error()})
	}
	mux.HandleFunc("GET /api/example", func(writer http.ResponseWriter, request *http.Request) {
		book, err := example(request.URL.Query().Get("version"))
		if err != nil {
			fail(writer, http.StatusBadRequest, err)
			return
		}
		writeJSON(writer, http.StatusOK, book)
	})
	mux.HandleFunc("POST /api/replay", func(writer http.ResponseWriter, request *http.Request) {
		defer request.Body.Close()
		request.Body = http.MaxBytesReader(writer, request.Body, maxBytes)
		book, err := decodeBook(request.Body)
		if err != nil {
			var sizeError *http.MaxBytesError
			if errors.As(err, &sizeError) {
				fail(writer, http.StatusRequestEntityTooLarge, errors.New("ledger must fit within 256 KiB"))
			} else {
				fail(writer, http.StatusBadRequest, err)
			}
			return
		}
		result, err := replay(book)
		if err != nil {
			fail(writer, http.StatusBadRequest, err)
			return
		}
		writeJSON(writer, http.StatusOK, result)
	})
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Cache-Control", "no-store")
		writer.Header().Set("X-Content-Type-Options", "nosniff")
		writer.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		mux.ServeHTTP(writer, request)
	})
}

func load(path string) (Book, error) {
	if path == "-" {
		return decodeBook(os.Stdin)
	}
	file, err := os.Open(path)
	if err != nil {
		return Book{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return Book{}, errors.New("choose a regular ledger file")
	}
	return decodeBook(file)
}

func run(args []string, output io.Writer) error {
	if len(args) == 0 || len(args) > 2 {
		return errors.New("usage: lotbook demo [original|corrected] | replay FILE | serve [PORT]")
	}
	option := ""
	if len(args) == 2 {
		option = args[1]
	}
	var book Book
	var err error
	switch args[0] {
	case "demo":
		book, err = example(option)
	case "replay":
		if option == "" {
			return errors.New("give a ledger JSON file or - for stdin")
		}
		book, err = load(option)
	case "serve":
		if option == "" {
			option = "8206"
		}
		port, err := strconv.Atoi(option)
		if err != nil || port < 1 || port > 65535 {
			return errors.New("choose a port from 1 to 65535")
		}
		address := fmt.Sprintf("127.0.0.1:%d", port)
		fmt.Fprintln(output, "LotBook is available at http://"+address+"/")
		server := http.Server{Addr: address, Handler: handler(), ReadHeaderTimeout: 3 * time.Second,
			ReadTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second}
		return server.ListenAndServe()
	default:
		return errors.New("choose demo, replay, or serve")
	}
	if err != nil {
		return err
	}
	result, err := replay(book)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(output)
	encoder.SetIndent("", "  ")
	return encoder.Encode(result)
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "LotBook:", err)
		os.Exit(1)
	}
}
