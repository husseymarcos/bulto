---
name: verify-csv-import
description: "Check that the CSV catalog import fast path still reads every file exactly like encoding/csv + ParseImportRows. Use before committing any change to CSV import parsing in internal/catalog/import.go (ParseImportCSV, its line/field splitting, parallel ranges, delimiter sniff, BOM or blank-line handling, ReadCSVRows) or to how jobs/import_catalog.go picks the CSV parser."
---

# Verify the CSV import

A catalog import is how a wholesaler loads or updates hundreds of products, tiers and prices at once. `ParseImportCSV` reads the uploaded CSV with a hand-written fast path: zero-copy splitting, its own blank-line and CR rules, and parallel line ranges for files of 1 MiB or more. Its doc comment promises the same result as the plain pipeline. This skill checks that promise on the real code.

- **Property.** For every byte string, `ParseImportCSV` returns the same imported rows (every field and row number), the same row errors and the same fatal error as `encoding/csv` (`FieldsPerRecord = -1`, `TrimLeadingSpace`, delimiter sniffed from the first line, BOM dropped) followed by `ParseImportRows`, on the serial path and on the parallel path at any worker count.
- **Harm.** If the fast path splits a file differently from standard CSV, an import silently stores wrong names, prices, stock or active flags on a workspace's products, drops or invents rows, or points the admin at the wrong row numbers in the error report.

Go has no verifier that runs on this code (it uses `unsafe` and goroutines), so the check runs the real `ParseImportCSV` against an independent oracle (`encoding/csv`) on generated inputs, in two parts:

- **Bounded check:** `TestImportCSVMatchesStdlibBounded` runs *every* input whose body is up to N symbols long, in serial mode and in parallel mode at 2, 3 and 4 workers. Each body goes behind each of four file starts in `csvEquivHeaders`. The symbols in `csvEquivAlphabet` cover each byte class the fast path branches on: a letter, a digit, `,`, `;`, LF, CR, a space, U+00A0 and U+0085.
- **Fuzz:** `FuzzImportCSVMatchesStdlib` searches arbitrary bytes, including `"`, past that bound, in serial mode and in parallel mode at the current `GOMAXPROCS` (at least 2 workers).

Both live in `internal/catalog/import_equivalence_test.go` and share the oracle `referenceImportCSV` and the comparison `diffImport`.

## Does my change touch the verified code?

Yes, if the diff touches any of these in `internal/catalog/import.go`: `ParseImportCSV`, `csvLineBounds`, `splitCSVLine`, `csvRangeStarts`, `parseImportCSVRange`, `offsetImportRows`, `trimLeadingSpace`, `csvParallelThreshold`, `ReadCSVRows`, or `readCSVSimple`. It also does if the diff touches `parseStoredImport` in `jobs/import_catalog.go`, which chooses the CSV path over XLSX. A change to the shared row code (`ParseImportRows`, `parseImportRow`, `importColumnsFor`, `cellAt`, `anyNonEmpty`, `ParsePriceText` and the other cell parsers) runs on both sides of the comparison, so this check cannot judge it. Run the check anyway, since a fast path can depend on it, but test the row code's own behaviour with the ordinary unit tests.

To see what changed since the last confirmed sync:

```sh
git diff c33f680d31a019afc735931cfcc5d7cafaffbc17 -- internal/catalog/import.go jobs/import_catalog.go
```

## Run

From the repo root. Run one at a time: this machine has little memory, and another agent may be building Go.

```sh
# Every change to covered code: bodies up to 5 symbols, 265,720 inputs × 4 modes, about 7 s.
CSV_EQUIV_MAX_LEN=5 go test -count=1 -run '^TestImportCSVMatchesStdlibBounded$' -v ./internal/catalog/

# Then fuzz past the bound. Results go to internal/catalog/testdata/fuzz/ only on failure.
go test -run '^$' -fuzz '^FuzzImportCSVMatchesStdlib$' -fuzztime 60s -parallel 2 ./internal/catalog/

# Before merging a rewrite of the fast path: bodies up to 6 symbols, 2,391,484 inputs, about 80 s.
CSV_EQUIV_MAX_LEN=6 go test -count=1 -timeout 15m -run '^TestImportCSVMatchesStdlibBounded$' -v ./internal/catalog/
```

While fuzzing, stretches of `0/sec` are the fuzzer shrinking newly found corpus entries, not a hang. The corpus is kept in Go's build cache, so each run starts where the last one stopped.

The bounded check also runs on every plain `go test ./...` at its default bound of 4 symbols (under 1 s), and the fuzz seeds run there too. `CSV_EQUIV_MAX_LEN` accepts 0 to 8. Each step up multiplies the time by about 9.

The tools are Go (the toolchain in `go.mod`) and its built-in fuzzer. Nothing else needs to be installed.

## Read the result

A pass ends with `checked N inputs … in 4 modes` and `PASS`. It covers only the bound or the fuzz time you ran (see Scope).

A failure names how many input/mode pairs disagree and shows the shortest ones, like this:

```
[parallel-2] input "sku,name\na\na": row error 1: fast path {Row:2 SKU:a Message:name is required}, stdlib {Row:3 SKU:a Message:name is required}
```

Read it as: in this mode, on this exact file, the fast path reported the second bad row as spreadsheet row 2, while the CSV standard puts it on row 3. The admin would be sent to the wrong row. A fuzz failure prints one input the same way and saves it under `internal/catalog/testdata/fuzz/FuzzImportCSVMatchesStdlib/`. After that, a plain `go test ./internal/catalog/` replays it.

Then decide whether it is a bug in the code or an error in the check:

1. Replay the input by hand with the two real calls, `ParseImportCSV([]byte(in))` and `ReadCSVRows` + `ParseImportRows`, in a scratch test. Use `csvParallelThreshold = 1` and `runtime.GOMAXPROCS(n)` for a `parallel-n` mode. Delete the scratch test afterwards.
2. If the two real calls disagree, the code breaks its promise: it is a **bug**. Report it with the input, the mode, the difference in the words of the message above, and the harm. Leave product code unchanged unless the user asks for a fix. Don't commit a failing fuzz input unless a fix lands with it, because it turns `go test ./...` red.
3. If they agree, the error is in the check. The only logic the oracle copies from the code is the BOM trim and the delimiter sniff (`;` wins when the first line has more `;` than `,`). If the code changed that rule on purpose, update `referenceImportCSV` to match and cite the commit. Any other disagreement between `ReadCSVRows` and `referenceImportCSV` means `readCSVSimple` no longer matches `encoding/csv`. That is a bug in `ReadCSVRows`, which tests and the quoted-file fallback call.

Do not widen the comparison in `diffImport`, drop a mode, or shrink the alphabet to make a failure go away.

## When the promise changes on purpose

If a change intends the fast path to read files differently from `encoding/csv`, for example by accepting a new delimiter, the promise itself changes:

- Change `ParseImportCSV`'s doc comment.
- Change `referenceImportCSV` to the new reading, still built on `encoding/csv`. Change the Property line above too.
- If the change brings a new byte class into the branches (a new delimiter, quote or line-end rule), add one symbol for it to `csvEquivAlphabet` or one file start to `csvEquivHeaders`.

Then show that the updated check still fails. Break the new code the way the property guards against, run the bounded check at bound 5, see it fail, and restore the code. These breaks failed at sync:

- Drop `base += r.records` in `ParseImportCSV`'s merge. Parallel rows get the wrong numbers.
- Drop the CR strip in `csvLineBounds`. `\r\n` lines count as records.
- Cut `csvRangeStarts` ranges at `at` instead of after the next newline. Cells get split mid-line.

Dropping the non-ASCII branch of `trimLeadingSpace` does **not** fail, and that is correct. `cellAt`, `hasNonSpace` and `importColumnsFor` trim Unicode spaces again, so the output does not change.

## Scope

**Verified.** The property holds for every body of up to 6 symbols over the alphabet, behind each of the four file starts, in all four modes, plus about 3 minutes of fuzzing over arbitrary bytes (more than 400,000 executions) on a loaded 4-core machine.

**Assumptions.**
- `encoding/csv` with this configuration is the reference reading of a CSV file.
- The parallel path depends on `GOMAXPROCS` (capped at 8) and on `csvParallelThreshold`. The check forces 2 to 4 workers with a threshold of 1 byte, so short files cross range boundaries. Production splits only files of 1 MiB or more, and we assume the range logic does not depend on absolute size.
- The bounded check proves nothing about longer bodies. The fuzzer only samples them.

**Not covered.**
- Whether `ParseImportRows` and the cell parsers (`ParsePriceText`, `parseActive`, `parsePackCount`, `matchStockStatus`) are right. Both sides share them.
- The XLSX path (`spreadsheetRows`).
- `jobs.ImportCatalog` chunking, the admin re-check and the database writes in `catalogwrite.Batch.ApplyRows`.
- Files over the 32 MiB job limit.
- Data races. Run `go test -race -run TestParseImportCSVParallelMatchesPipeline ./internal/catalog/` for those.

## Coverage record

| Check | Covers | Last confirmed at |
|---|---|---|
| `TestImportCSVMatchesStdlibBounded`, `FuzzImportCSVMatchesStdlib` | `internal/catalog/import.go`: `ParseImportCSV`, `csvLineBounds`, `splitCSVLine`, `csvRangeStarts`, `parseImportCSVRange`, `offsetImportRows`, `trimLeadingSpace`, `csvParallelThreshold`, `ReadCSVRows`, `readCSVSimple`; `jobs/import_catalog.go`: `parseStoredImport` | `c33f680d31a019afc735931cfcc5d7cafaffbc17` |

Move the sync commit forward only after you have read the covered code at the new commit, confirmed that the check still describes it (the same functions, the same branches, and the same oracle rule for BOM and delimiter), and seen the check pass at bound 5 and under 60 s of fuzzing. If a check is failing or blocked, leave its commit where it is and say why. For drift that built up across commits made without this skill, use `/maintain-formal-verification-skill`.
