# SerieX Tax

SerieX Tax prepares and plans a US household's federal individual income tax return. The five steps are Documents, Details, Return, Plan, and Print and file. A plan is a separate what-if: editing its strategies does not change the papers or answers used for the return.

Personalized recommendations on Home and in Plan use household records, projected income and optional answers. Follow-up questions branch by activity, and each recommendation links to a guide and its tools.

Planning tools produce editable household worksheets, policy drafts for signature, expense reports and first-year rental depreciation comparisons. Open them from Plan, a strategy card or the technique guide. Each generated document has review steps and primary sources.

The app includes manual tax-document entry, rough estimates and pay-stub projections, Schedule C business income, sourced line explanations, findings, 22 strategy types, saved/chosen plans, plan comparisons, a two-year view, a plan finder, official-form PDF packages, and planning reports. Data is kept in one local `.sxt` file per household, with backups. Social Security numbers, bank numbers and identity protection PINs are requested only at print time. Remembering them is optional and stores them encrypted outside the household file and its backups.

This version covers federal individual returns, not state returns or electronic filing. Brokerage statement recognition is planned for a later version. Rental property, partnership/S-corporation/trust pass-through income, farm income, foreign income, Marketplace health-insurance reconciliation, and amended returns need other software. The app reports unsupported items rather than completing a return that depends on them. Preparer mode supports notes, sign-off, and a limited set of Form 1040 line replacements with a required reason; unsupported replacements are refused.

## Run locally

Requires the Go toolchain specified in `server/go.mod`, Node.js and npm. Build the browser app and server:

```sh
cd tax/web
npm ci
npm run build
cd ../server
go build -o ./seriex-tax .
./seriex-tax -host 127.0.0.1 -port 8070 -web ../web/dist -data ./data
```

Open `http://127.0.0.1:8070`. The sample household is available from the start screen. To work on the browser app, run `npm run dev` in `tax/web`; `SXT_API` selects its server address. `-books` and `-payroll` select the local SerieX servers used for the app switcher and imports; set either to an empty string to hide that app.

Tax tables and embedded forms are dated snapshots. The app shows each amount's source and publication status. A planning year has no filing package. Draft IRS forms cannot be saved as final filing copies, and final copies require the server's readiness checks to pass. Printed forms contain drawn values rather than editable fields. A draft or plan is clearly marked as not for filing.

## Check changes

```sh
cd tax/server
go build ./...
go vet ./...
go test -race -count=1 ./...
cd ../web
npm run typecheck
npm run build
```

The complete test suite includes real local HTTP listeners and real SQLite household files. A restricted environment that denies local network ports cannot run the listener-dependent tests or a full browser flow. Such a failure is not a passing verification result.

For a full release check, use the actual browser and PDFs for the Ferrante sample, a single freelancer with estimated payments, and retirees with Social Security and an individual retirement account withdrawal at age 73. For each household, review the return and line sources, change a document, use Undo/Redo, save and compare plans, run/stop the plan finder, save every available PDF, inspect every rendered page and compare its amounts with the screen, test a backup/restore, and start the next planning year. A final-copy check uses a complete 2025 household and made-up identity numbers; 2026 draft forms must remain blocked from final filing copies.

The SerieX desktop app starts Tax with Books and Payroll. Use the apps button or choose SerieX Tax from the Go menu. Tax opens its own household file.

In Plan, the **Technique guide** explains federal rules, examples, documentation and sources. Family payroll, software cost recovery and reviewed oil-and-gas operating deductions can be modeled in Schedule C scenarios. The corporation worksheets compare owner pay, retention and eventual dividends and outline formation, LLC classification and S election revocation. Corporate and state returns need separate preparation. On household Home, **AI assistants** offers a separate local connection for Claude Desktop and Codex. Sharing lasts until Tax closes. Read access covers recommendations, summaries and comparisons. The household can separately grant access to create named plans, or plans and worksheets. Generated worksheets appear in Plan under Strategy tools.
