# LotBook

LotBook reconciles a trade ledger after purchase or sale corrections. Its Go engine tracks first-in, first-out lots for each asset and reports the cost basis each sale consumed. The local dashboard exposes the result and each adjustment.

## Run

Use Go 1.24 or later. From the repository root, run the local dashboard or inspect either sample at the terminal.

~~~sh
go run . serve
go run . demo original
go run . demo corrected
go test ./...
~~~

Open [the dashboard](http://127.0.0.1:8206/). Select **Corrected purchase price** and load the sample. The correction raises the first lot's unit price from $12 to $13. The sale still takes 10 units from the first lot and 2 from the next. Its realized gain moves from $52.85 to $42.85. The total remaining cost basis across both assets stays $110.35.

## Replay a different ledger

Use **Analyze ledger JSON** or run `go run . replay ledger.json`. The amount fields use USD cents and quantities use whole units. File order defines the trade order. IDs must be unique and asset symbols uppercase. Fees default to zero.

~~~json
{
  "events": [
    {"id":"buy-1","kind":"buy","asset":"ALFA","quantity":5,"priceCents":1000,"feeCents":4},
    {"id":"sell-1","kind":"sell","asset":"ALFA","quantity":2,"priceCents":1200,"feeCents":2},
    {"id":"fee-fix","kind":"correct","target":"buy-1","quantity":5,"priceCents":1000,"feeCents":5}
  ]
}
~~~

`correct` replaces the quantity, unit price, and fee of an earlier active trade at its original position in the ledger. `void` uses `id`, `kind`, and `target` to remove an earlier active trade from the effective replay. The input history is preserved. A revision that creates an oversale makes the whole replay invalid.

## Accounting model

A purchase adds its fee to the lot cost. A sale subtracts its fee from proceeds. For a partial sale, remaining basis is the original basis times the remaining fraction of the lot, rounded half-up to a cent. The allocation is the previous remaining basis minus the new remaining basis. Splitting a sale cannot change the total basis assigned to its units. Per-position and portfolio totals use bounded integer arithmetic and the engine rejects more than 512 events or 256 KiB of input.

This fictional long-only model does not include market data, tax rules, short positions, splits, or fractional units. It separates activity by asset and exposes acquisition, recognized, and remaining basis for reconciliation. The tests cover adjustment validation, FIFO allocation, aggregate reconciliation, split rounding, and the shared CLI and HTTP report.

[Engineering walkthrough](ENGINEERING.md) covers a reproducible comparison, the expected evidence, and the model boundary.
