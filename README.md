# Fabric Bolt (Thaan) Barcode & Remnant-Length Tracker

A free, single-binary register for cloth sold by the metre. Every bolt (thaan) gets a **Code 128 barcode** carrying its design, **shade lot**, width and starting length; every cut is recorded against the bolt it came off; and the remaining length on each roll is **derived by replaying those cuts, never stored**.

The part that matters most: **it never adds two dye lots together as though they were one continuous piece of cloth.**

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, open-source tools for micro and small businesses in India and the Philippines.

**Explainer and worked example:** <https://sreenivas-sadhu-prabhakara.github.io/fabric-bolt-thaan-barcode-remnant-length/>

---

## What it does

- **Gives every bolt an identity** — a bolt code, a Code 128 label, and the four facts that decide what the cloth is: design/quality, **shade lot**, width, and whatever is known about the starting length. The label prints the shade lot as large as the design, and deliberately does *not* print a remaining length, which would be wrong the moment the next cut is made.
- **Derives the remaining length; never stores one.** Ask what is on a bolt and the tool replays every live entry about it and gives you the figure *and the entries behind it*.
- **Answers the shade-lot question** — can this customer's twenty metres be served without a visible colour step in the finished garment? See below.
- **Refuses to record the impossible.** A cut longer than what is left is not clamped to nought and never goes negative: it is reported as a reconciliation error naming the bolt and the discrepancy.
- **Makes re-measurement first-class.** A physical re-measure is an adjusting entry *with a reason*, never a silent overwrite, and the drift between ledger and rule is kept and reported.
- **Keeps "we do not know" out of the arithmetic.** A bolt with no recorded length has no length — not nought, not full.
- **Lists the short ends and what is moving** — remnants at or under your threshold, and metres cut per design with the days of cover that implies.
- **Exports** the stock sheet and the whole ledger as CSV, each figure carrying its unit and its derivation.

## Who it's for

Fabric wholesalers, retailers and warehouse stores selling cloth by the metre, in **India** and the **Philippines** — the shops where the person at the counter is also the person who does the stock-take, and where "how much is left on that thaan?" is answered by pulling the roll down and guessing.

It is equally useful for a godown with two hundred bolts and a counter with twenty.

## The shade lot, and why one availability figure would be a lie

Adding up the metres on every bolt of a design and printing one number implies there are that many **continuous, matching** metres on the rack. There are not.

Two bolts of the same design from different dye lots **are not the same cloth**. Each lot is a separate run through the dye bath; the shade difference is invisible on the rack, invisible when the two pieces are held side by side under a tube light, and perfectly visible across a seam in daylight. The customer sees a fault, and they are right.

So an availability question gets one of five answers, each naming the bolts it means:

| Answer | What it means |
|---|---|
| **From one bolt** | One roll covers it: one piece, one shade. Among the bolts that could, the **shortest** that covers is chosen, so short ends get used and long rolls stay whole. |
| **From one lot, in pieces** | No shade step, but the cloth comes in several pieces — how many and how long is stated before cutting. |
| **Only by mixing lots** | A warning, not an availability. States how much the best single lot can give, and says to sell that and order the rest if the cloth is for one garment. |
| **Not enough** | With the shortfall. |
| **Cannot say** | There are bolts that might cover it and nobody has measured them. |

A bolt with **no lot marking** gets a lot of its own, matching no other bolt — including the other unmarked bolts of the same design. An unmarked bolt is not known to match anything, and treating "we do not know" as "they match" is how a shade step reaches a customer.

## The rules it implements

There is **no statutory content in this tool** — no tax, no invoice, no HSN code, no return, no deadline. Nothing here cites a regulation, because nothing here is governed by one. What follows is therefore not a table of law but a table of **this tool's own rules**: the arithmetic and the invariants, each implemented in one named place and each with its own test.

| Rule | What it says | Where it lives | Tested in |
|---|---|---|---|
| **Lengths are integer millimetres** | No binary float ever touches a length. A metre figure with more than three decimal places is refused, not rounded. | `internal/bolts/units.go` | `units_test.go` |
| **Money is integer minor units** | Paise or centavos as `int64`; rates parsed from strings by digit arithmetic. | `internal/bolts/units.go` | `units_test.go` |
| **Value rounding: half up** | `length_mm × rate_per_metre_minor ÷ 1000`, rounded **half up** to the nearest minor unit. The total is the sum of the rounded bolt values. Printed on the stock sheet and at the foot of the CSV. | `ValueMinor` in `units.go` | `units_test.go` |
| **Remaining length is derived, never stored** | No field anywhere holds "metres left". Every figure comes from replaying the ledger in recording order. | `Replay` in `internal/bolts/register.go` | `register_test.go` |
| **Append-only; corrections supersede** | No edit path, no delete path. A correction is a new entry naming the one it replaces; both stay, the superseded one marked. Corrections chain forward and cannot fork or cross bolts. | `Append`, `checkSupersede` | `register_test.go` |
| **Two kinds of time, kept apart** | The machine clock at recording (`RecordedAt`, a `time.Time`) and the day the operator *asserts* it happened (`EventDate`, a `Date`). Replay uses recording order only. A future event date is refused; one more than 60 days back is refused. | `entry.go`, `date.go` | `register_test.go` |
| **A cut cannot exceed the remainder** | Refused at entry, naming the bolt and the shortfall. In a hand-edited file, reported as a reconciliation fault — never a negative length, never clamped to nought. Bolts in that state are excluded from availability and valuation, and named. | `FaultOverCut` in `register.go` | `register_test.go` |
| **Unknown is not zero and not full** | A bolt with no recorded starting length has no remaining length. "No cuts recorded" never makes a bolt full, and a supplier's ticket figure never makes it verified. | `BoltState.RemainingKnown`, `.Verified` | `register_test.go` |
| **Dye lots are never summed** | Availability is answered per lot. The cross-lot figure exists only inside the lot-spanning warning. An unmarked bolt is its own lot. | `LotKey`, `Available` in `availability.go` | `availability_test.go` |
| **Drift is kept, not corrected away** | A re-measure records what the ledger said, what the rule said, the difference, the cloth cut between measurements, and the reason. Reported per bolt and per 100 m cut. A first measurement of a never-measured bolt reports *no* drift rather than nought. | `Measurement`, `Drift` | `register_test.go`, `report_test.go` |
| **Every figure states its derivation** | Each remaining length, value and availability answer carries a sentence naming the entries behind it; it travels into the CSV export. | `Derivation`, `remainingSentence` | `register_test.go`, `csv_test.go` |
| **A failure never reads as a success** | An unknown bolt code is a 404 that says it is *not* an empty bolt. Unmeasured and unreconciled bolts are named in every report that leaves them out. An empty list is never `null`. | throughout | `availability_test.go`, `report_test.go`, `server_test.go` |
| **Code 128 Set B** | 107-symbol table, modulo-103 check character, 10-module quiet zones. See the accuracy note below. | `internal/bolts/code128.go` | `code128_test.go` |

Your own thresholds — what counts as a remnant, how long before a bolt wants re-measuring, the movement window — are settings, not rules, and the tool's defaults are shown beside each in the interface.

## Install and run

```sh
git clone https://github.com/Sreenivas-Sadhu-Prabhakara/fabric-bolt-thaan-barcode-remnant-length.git
cd fabric-bolt-thaan-barcode-remnant-length
go build .
./fabric-bolt-thaan-barcode-remnant-length
```

Open `http://127.0.0.1:8080`. Go 1.25 or later; **no dependency outside the Go standard library**, the barcode encoder included.

```sh
# somewhere else, on another port
./fabric-bolt-thaan-barcode-remnant-length -addr 127.0.0.1:9000 -data ~/Documents/shop/bolts.json
```

Tests:

```sh
gofmt -l .      # must print nothing
go vet ./...
go test ./...
```

## Scope and accuracy — what it does NOT do

- **No statutory content whatsoever.** No tax, invoice, HSN code, e-way bill or return. If you need a tax invoice, that is a different tool.
- **No claim of scanner compatibility.** The Code 128 encoder is implemented in full and tested against the symbology's structural rules, against patterns stated in the specification's own prose, against check characters computed by hand, and against a decoder that refuses a symbol with one module flipped. **It has never been tested against a physical barcode scanner.** Print a label and scan it with the reader you actually own before relying on it.
- **It does not read barcodes from a camera.** It prints them and accepts them typed — which is what a USB wedge scanner does.
- **It does not know what is on your rack**, only what is in the register. A bolt nobody booked in cannot appear in any figure.
- **It does not sync between devices.** One machine, one file. No server, no cloud, no account, and **no outbound network connection of any kind** — no telemetry, no update check.
- **It does not price, invoice or bill.** The rate per metre is there to value stock.
- **It does not import a register.** A ledger that can be replaced wholesale is not append-only in any sense that matters. Exports are read-only.
- **The stock value is an aid to a stock-take, not a stock-take.** Count the rack.

### Your data

One JSON file on your machine, written atomically (temporary file, then rename), mode `0600`. It holds your bolts, your customers' names where you typed them, your rates and your whole cut history. **Anyone who can read that file can read all of it** — keep it where you keep the rest of the shop's books, and back it up. A data file that will not parse stops the tool with a message saying the file has not been touched; it is never silently replaced with an empty register.

## Related tools in this catalogue

- [FIFO/FEFO Batch & Expiry Inventory](https://sreenivas-sadhu-prabhakara.github.io/fifo-fefo-batch-expiry-inventory/) — replay-the-entries stock for goods that go off rather than goods that get cut
- [ScanCat — Barcode to Price List](https://sreenivas-sadhu-prabhakara.github.io/scancat-barcode-price-list/) — building a digital price list from what is on the shelf
- [Par-Level Reorder & Supplier Order Pad](https://sreenivas-sadhu-prabhakara.github.io/par-level-reorder-supplier-order-pad/) — when to reorder and how much
- [Service-Van Parts Inventory](https://sreenivas-sadhu-prabhakara.github.io/service-van-parts-inventory/) — per-van stock from replayed movements
- [TileTally — tile, paint & flooring estimator](https://sreenivas-sadhu-prabhakara.github.io/tiletally-tile-paint-flooring-estimator/) — the same dye-lot problem on a tile counter
- [4-Point Fabric Inspection Logger](https://sreenivas-sadhu-prabhakara.github.io/4-point-fabric-inspection-logger/) — grading cloth on the roll before it reaches the rack
- [Dye House Recipe & Batch-Lot Manager](https://sreenivas-sadhu-prabhakara.github.io/dye-house-recipe-batch-lot-manager/) — where the shade lots come from
- [Lab Sample Barcode Chain-of-Custody](https://sreenivas-sadhu-prabhakara.github.io/lab-sample-barcode-chain-custody/) — where this tool's Code 128 encoder was written

## Licence

MIT. See [LICENSE](LICENSE).
