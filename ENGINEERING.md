# Engineering walkthrough

## Reproduce the comparison

Use the [README setup](README.md) to start the bundled demo and run the checks.

Replay buys and sells, then apply the bundled historical purchase correction. Follow one sale into the lots it consumed.

## Verify the result

The correction changes realized gain by $10. Reconcile remaining units and cost basis with the corrected lots.

## Explain the tradeoff

Deterministic FIFO handles the documented event types in exact units. Tax treatment, corporate actions, wash-sale rules, and cross-currency basis require separate models.
