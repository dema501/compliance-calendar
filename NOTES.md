# NOTES.md — Participant Compliance Calendar

![Participant A1001 compliance calendar for October 2026, with the day tooltip open](screenshots/participant-calendar-a1001-2026-10.png)

_Participant A1001, October 2026 (`AS_OF=2026-10-21`): met/unmet days with wear and sync indicators, "No watch activity" and "Waiting to sync" labels, today highlighted, and the day tooltip._

## 1. How to Run the App & Tests

### Full Stack (Apple `container-compose` / Docker Compose + `umputun/reproxy`)

```bash
make dev
# Or directly with Apple container-compose:
container system start
sudo container system dns create compliance-calendar  # one-time
cd frontend && bun run build && cd ..
container-compose up --build
```

Apple `container` has no inter-container DNS until a domain named after the compose project is registered, so without the one-time `dns create` step the frontend can't resolve `backend`. `container-compose` also ignores shell variables in `environment:`; `AS_OF` and `DEBUG` come from `.env` (Docker Compose reads the same file), so change the date there.

- **Frontend UI (SPA + `/api` reverse proxy)**: [http://localhost:3000](http://localhost:3000) (redirects `/` → `/participants/A1001`)
- **Backend API**: [http://localhost:8080/api/studies/alpha/participants/A1001/calendar?month=2026-10](http://localhost:8080/api/studies/alpha/participants/A1001/calendar?month=2026-10)

### Local Development (Go + Bun without Docker)

```bash
# Terminal 1 — Backend (reads AS_OF from env, defaults to 2026-10-21)
cd backend && AS_OF=2026-10-21 SEED_DIR=../seed HTTP_PORT=8080 go run ./cmd/rest

# Terminal 2 — Frontend (Bun + Vite dev server on http://localhost:5173)
cd frontend && bun install && bun start
```

### Running Tests, Typechecks & Code Generation

```bash
make test       # Runs `go test -v -race ./...` (backend) and `bun test` (frontend)
make check      # Runs `go vet ./...` (backend) and `bun check && bun fmt --check` (frontend)
make generate   # Runs `go generate ./...` (oapi-codegen + openapi-typescript)
```

---

## 2. Key Architectural Decisions & Trade-Offs

A quick note on the overall approach: I used this exercise as an excuse to learn some new tools. The domain is small and well-specified, so it felt like a safe place to try things I don't use day to day. Most of the stack choices below come from that, not from a belief that they're the "right" answer for every project.

- **samber/do instead of Google Wire.** At work I use Wire for dependency injection, so I picked [`samber/do`](https://github.com/samber/do) here to see how a runtime container compares to compile-time codegen. Everything (config, seed store, handler, server) is wired in `backend/internal/app/container.go`, which makes it easy for the `httptest` suites to spin up an isolated app with a custom `AS_OF`. My take so far: less ceremony than Wire, but wiring mistakes surface at startup instead of at compile time.
- **chi instead of Echo.** I use Echo in production, so I went with [`chi`](https://github.com/go-chi/chi) to see how a "just `net/http`" router feels. Combined with `oapi-codegen`'s chi server interface, it stays very close to the standard library. The downside is that you assemble more yourself (error handlers for unknown routes and `405`, for example).
- **shadcn/ui on the frontend.** I wanted to see how easy [shadcn/ui](https://ui.shadcn.com) really is. Buttons, cards, select, tooltip, alert and skeleton all come from it. The calendar grid itself is hand-built with CSS Grid, as the spec requires. Pulling components in with `bunx shadcn add` was smooth. Theming took more fiddling than I expected.
- **OpenAPI first.** `api/openapi.yaml` is the source of truth. `go generate ./...` produces the Go types and chi bindings (`oapi-codegen`) and the TypeScript types (`openapi-typescript`, used by `openapi-fetch`), so backend and frontend can't drift apart silently.
- **Domain logic kept pure.** Day-state rules (`EvaluateDay`) and the Sunday-to-Saturday grid (`BuildMonthCalendar`) live in `backend/internal/compliance` with no HTTP or storage imports, which made them easy to test. All dates are plain `YYYY-MM-DD` strings. `time.UTC` is used only for weekday arithmetic, never for time zone conversion.
- **"Today" comes only from `AS_OF`.** The backend reads it from the environment (via `go-flags`, falling back to `2026-10-21`) and fails at startup if it isn't a valid date. To keep the calendar JSON exactly as in the README, the frontend learns `asOf` from an `X-As-Of` response header and from the participants list endpoint.
- **Errors look the same everywhere.** Every failure, whether from a handler, parameter parsing, an unknown route, a `405` or a `429`, returns the same `{ "error", "code" }` JSON body. Codes are built with `samber/oops`, and requests are logged through `samber/slog-chi`.
- **Generous rate limiting.** I wanted some protection without the grading script ever tripping it, so there's a per-IP token bucket via [`tollbooth/v8`](https://github.com/didip/tollbooth): 100 req/s sustained, bursts up to 500 (`LIMITS_MAX_REQUESTS_PER_USER`, `LIMITS_MAX_BURST_PER_USER`; `0` turns it off). It keys on the real TCP peer and runs before `RealIP`, so faking `X-Forwarded-For` doesn't help. The trade-off is that behind `reproxy` all browsers share one bucket, which is fine at this scale.
- **Serving.** The frontend is a static build served by `umputun/reproxy`, which also proxies `/api` to the backend, so the browser only ever talks to one origin.

---

## 3. Spec Ambiguities & How We Resolved Them

- **Wireframe vs. `README.md` Indicators**: Some days in `wireframes/participant-calendar.png` only show a wear or sync icon, whereas `README.md` states both must be shown separately on each day cell. Per `README.md` ("this document wins"), every `MET` and `UNMET` cell renders **both** the Watch Wear and Watch Sync indicators side-by-side, with a `✓` or `!` status badge so compliance never relies on color alone, plus a `shadcn/ui` `Tooltip` and `aria-label` exposing exact hours and sync counts.
- **Outside-Month Days**: Trailing/leading days Completing the Sunday–Saturday grid render their full compliance state from the API with secondary visual styling (`opacity-65` and regular-weight muted date numbers).
- **`NO_ACTIVITY` Days vs. Empty State**: Missing records in `seed/daily.json` evaluate to `NO_ACTIVITY` (on/before `asOf`) and render the wireframe's `#F5F6F7` `"No watch activity"` pill inside the cell without extra banners above the grid; a dedicated Empty State card is shown if `days` is empty.

---

## 4. Known Issues

- **Legend placement doesn't match the wireframe.** The wireframe puts the legend (watch wear, watch sync, Met, Unmet) on its own row below the month header, left-aligned and prefixed with a `LEGEND:` label. I put it on the same row as the month title, pushed to the right (`ParticipantCalendarPage.tsx`, the `justify-between` row around `MonthNavigator` and `CalendarLegend`). It's purely a layout difference with no functional impact. The fix is to stack the two in a column with the legend left-aligned.
