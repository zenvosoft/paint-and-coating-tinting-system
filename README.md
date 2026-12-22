# Paint and Coating Tinting System

Calculates how much colorant turns a base paint into a wanted colour, and keeps every match for the next order. It is for paint shops, trade counters and small coating makers that tint cans with a dispenser and match samples of customers.

**Status:** compiled with Go 1.27.5 and checked on Windows on 22 December 2026 by an automated run
through its pages, forms and API with test data, and by unit tests of the colour calculations. It has not been used in production and was not
tested with real paint, a real spectrophotometer or a real dispenser: try it with your own bases and colorants first.

## Features

- **Recipe calculation** from a measured sample: the best combinations of one, two or three colorants, with expected colour difference and cost.
- **Lamp light check**: the match is also calculated for illuminant A when a reflectance curve is known.
- **Match archive** by customer, project and sample, together with the colours of your colour cards.
- **Similar colours and mistints**: a new match first shows formulas and shelf cans that are already close.
- **Trials** with CIEDE2000 difference and the direction in words, and a calculated correction for the same can or for a new one.
- **Approved versions**: a draft can only be tinted into sample cans.
- **Doses per can**, rounded to the step of the dispenser, with the colour error that the rounding causes. Also in ounces and 1/48 shots.
- **Can checks**: room in the can, colorant limit of the base, smallest dose and the VOC limit that you enter.
- **Canisters** with level, reserve, lot, pump check by weight and purge interval. An empty or unchecked pump stops the job.
- **Counter board**: to tint, to shake and check, ready to collect, and a can label to print.
- **Reports**: sales by base, colorant use, mistint rate and reasons, matches right in the first trial, with CSV export.

## How it works

1. A colour manager adds colorants and bases, and measures one drawdown of each colorant in each base.
2. The counter measures the sample of a customer and saves it as a match. Similar colours and mistints appear on the same page.
3. The program calculates recipes in the chosen base. The counter saves one as a draft and tints a sample can.
4. The dry sample is measured. Outside the tolerance, the program calculates a correction.
5. A colour manager approves the version. Now all can sizes can be ordered.
6. For each job the page shows the doses for one can. The counter starts the dispenser at the machine and saves the number of tinted cans. The canister levels go down.
7. The can is shaken, compared and collected. A can with a wrong colour goes to the mistint shelf and the job waits for a new one.

<!-- included -->
## Included in the application

- Setup page that creates the first administrator with a one-time code from the console
- Users with four roles, password change and an administrator page to manage them
- API tokens with their own role, which can be revoked at any time
- Audit trail of changes, with who, when and what
- Download of a backup of all records from the browser
- Pages that adapt to phones, tablets and wide screens, and a print layout
- One program file with all pages inside: no database server, no Node.js, no Docker, no third-party packages
<!-- /included -->

## Run

Needs Go 1.24 or later and nothing else.

    go run .

Open http://127.0.0.1:8072 and enter the setup code printed in the terminal.

| Variable | Default | Meaning |
|---|---|---|
| `ADDR` | `127.0.0.1:8072` | listen address |
| `DATA_DIR` | `data` | data folder; one running copy per folder |
| `TLS_CERT`, `TLS_KEY` | – | serve HTTPS |
| `COOKIE_SECURE` | – | set to `true` behind an HTTPS proxy |

## Set up

1. Under Settings, enter the match tolerance, the purge interval and the pump limits. The values at the start are only examples.
2. Add the colorants with density and VOC from their data sheets.
3. Add the bases with can sizes, the room for colorant and the largest amount of colorant. VOC limits depend on country, product type and date: enter the one that you have verified.
4. To calculate recipes, measure the untinted dry base and one drawdown of each colorant in it. Use 16 values from 400 to 700 nm, or 31 values each 10 nm. Films must be opaque and dry.
5. Without measurements, enter formulas by hand or import those of your paint supplier as CSV.
6. Add the dispenser with its step and smallest dose, then the canisters. Refill, purge and check each pump once.

## Rules and formulas

- Surface correction (Saunderson): R∞ = (R − K1) / (1 − K1 − K2 + K2 × R). K1 and K2 are settings.
- Absorption and scattering (Kubelka-Munk): K/S = (1 − R∞)² / (2 × R∞), for each of 16 wavelengths.
- K/S of the paint = K/S of the base + sum of (K/S of the colorant per ml × ml per litre). The colorant value is the difference between drawdown and base, divided by the amount in the drawdown.
- The recipe with the smallest distance in L\*a\*b\* is found by damped least squares, without negative amounts and within the colorant limit of the base. L\*a\*b\* is for D65 and the 10° observer.
- ΔE is CIEDE2000 with all weights 1. The calculation is tested with published test pairs.
- Correction: the difference between measured and expected colour of the trial is taken as the error of the model, and the new recipe aims beside the target by it.
- Dose in ml = ml per litre × litres of base in the can, rounded to the step of the dispenser. 1Y = 1 US fluid ounce = 29.5735 ml.
- VOC of the tinted paint in g/L = (VOC of base × litres + sum of VOC of colorant × litres) / total litres. This is a simple mix by volume, not a test method.
- Pump error = (weight / density − ordered volume) / ordered volume × 100.
- A pump can be used when its last check is valid and within the limit, the nozzles were purged in time, and the reserve stays in the canister.
- Approval needs a last trial within tolerance, or a reason. A new approved version replaces the old one for the same colour and base.
- Mistint rate = mistinted cans / (collected + mistinted cans) × 100.

<!-- pages -->
## Pages

| Page | Address | Lowest role |
|---|---|---|
| Tinting counter | `/dashboard` | Viewer |
| Colours and matches | `/colours` | Viewer |
| Jobs | `/jobs` | Viewer |
| Mistints | `/mistints` | Viewer |
| Dispensers | `/dispensers` | Viewer |
| Bases | `/bases` | Viewer |
| Colorants | `/colorants` | Viewer |
| Reports | `/reports` | Viewer |
| Settings | `/settings` | Colour manager |
| Users | `/admin/users` | Administrator |
| API tokens | `/admin/tokens` | Administrator |
| Audit trail | `/admin/audit` | Administrator |
| Download backup | `/admin/backup` | Administrator |
| Public start page | `/` | none |
| Health check | `/healthz` | none |
<!-- /pages -->

## Roles

| Role | Can do |
|---|---|
| Viewer | see everything and export |
| Counter staff | add matches, calculate, enter drafts and trials, tint, check and hand over jobs, handle mistints, refill, purge and check pumps |
| Colour manager | also approve and stop formulas, import, bases, drawdowns, colorants, dispensers, canister levels and settings |
| Administrator | also users, API tokens and backup |

## API

A program at the dispenser reads the waiting jobs and reports tinted cans. A colour measuring program can ask for a recipe. Create a token with the role Counter staff under API tokens.

    curl -H "Authorization: Bearer TOKEN" "http://127.0.0.1:8072/api/v1/jobs?dispenser=D1"

    curl -X POST -H "Authorization: Bearer TOKEN" -H "Content-Type: application/json" \
      -d '{"cans":1}' http://127.0.0.1:8072/api/v1/jobs/3/tinted

    curl -X POST -H "Authorization: Bearer TOKEN" -H "Content-Type: application/json" \
      -d '{"base_id":1,"lab":{"l":70,"a":-10,"b":8}}' http://127.0.0.1:8072/api/v1/match

`reflectance` with 16 or 31 values in % can be sent instead of `lab`. A match through the API is not stored. Refused values return status 422 with the reason in `error`.

<!-- endpoints -->
### All API endpoints

| Method | Address | Lowest role |
|---|---|---|
| GET | `/api/v1/colours` | Viewer |
| GET | `/api/v1/jobs` | Viewer |
| GET | `/api/v1/jobs/{id}` | Viewer |
| POST | `/api/v1/jobs/{id}/tinted` | Counter staff |
| POST | `/api/v1/match` | Counter staff |
<!-- /endpoints -->

## Limits

- The calculation uses one constant per colorant and wavelength. It is good for light and medium colours in white bases. In deep and clear bases it is only a first guess.
- It does not calculate hiding power, gloss, metallic or pearl effects, and does not predict fading. Check that a colorant is suitable for outdoor use yourself.
- Curves are used each 20 nm. The calculated L\*a\*b\* can differ from the instrument by some tenths. Use the same kind of values for target and trial.
- It has no driver for an instrument or dispenser. It does not start a pump; devices connect through the API, by CSV file or by typing.
- Formulas and colour cards of paint makers are not included. Import only data that you are allowed to use.
- The VOC figure helps to find mistakes. It is not proof that a product meets a regulation.
- Stock of base cans, invoices and payment are not included. Colorant for purges is not counted: correct the canister level when needed.
- Colours on the screen are approximate and must not be used to judge a match.

<!-- zenvosoft -->
## Data and security

- Data is stored in the data folder. Every change is written to disk before it is confirmed, and replayed after a crash.
- Passwords are stored as salted PBKDF2-SHA256 hashes with 600,000 rounds. API tokens are stored as hashes only.
- Sign-in is blocked for a few minutes after repeated wrong passwords, and sessions end after 12 hours.
- Forms are protected against cross-site requests, and pages are sent with a content security policy.
- The server listens on this computer only until you change `ADDR`. Turn on HTTPS before you use it over a network.
- To restore the records, save the backup as `snapshot.json` in an empty data folder and start the application. Files that the application keeps outside its records, where it has any, must be copied separately.

## Project layout

    main.go                 settings and start
    internal/domain/        records, business rules and calculations
    internal/handlers/      pages, forms, CSV exports and JSON API
    internal/platform/      storage, sign-in, audit trail and web server
    ui/templates/           HTML pages
    ui/static/              styles

Build one program file with `go build -trimpath -o bin/ .`

## About Zenvosoft

[Zenvosoft](https://www.zenvosoft.com) provides engineering and technology services for small and medium
businesses, with 20+ years of experience in software, automation and IT projects. We start with the work
your team does today, agree on a measurable result, and hand over code and documentation your team can maintain.

**What we do**

- [AI engineering](https://www.zenvosoft.com/services/ai-solutions)
- [Factory automation](https://www.zenvosoft.com/services/factory-automation)
- [Custom software](https://www.zenvosoft.com/services/custom-software-development)
- [Business automation](https://www.zenvosoft.com/services/business-process-automation)
- [Cloud and DevOps](https://www.zenvosoft.com/services/cloud-devops)
- [Data and analytics](https://www.zenvosoft.com/services/data-engineering-analytics)
- [Managed IT and security](https://www.zenvosoft.com/services/managed-it-cybersecurity)
- [Digital platforms](https://www.zenvosoft.com/services/commerce-digital-platforms)
- [SEO, technical SEO and AEO](https://www.zenvosoft.com/services/seo-technical-seo-aeo)

## Contact

Do you want this application adapted to your site, connected to your machines or ERP, or installed for you?

- Contact page: https://www.zenvosoft.com/contact
- Email: [hello@zenvosoft.com](mailto:hello@zenvosoft.com)
- Website: https://www.zenvosoft.com

## Contributors

Designed, written and maintained by **Zenvosoft**.

Copyright 2026 Zenvosoft.
<!-- /zenvosoft -->
