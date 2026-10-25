Participant Compliance Calendar API

was built to serve participant smartwatch wear and sync compliance data day by day for a Sunday–Saturday calendar month grid.

## Compliance Calendar

### Get Participant Calendar

```bash
curl -X "GET" "http://localhost:8080/api/studies/alpha/participants/A1001/calendar?month=2026-10" \
     -H 'Accept: application/json, text/plain, */*' \
     -H 'Content-Type: application/json'
```

```javascript
// Participant Calendar (GET http://localhost:8080/api/studies/alpha/participants/A1001/calendar?month=2026-10)
await fetch("http://localhost:8080/api/studies/alpha/participants/A1001/calendar?month=2026-10", {
    "method": "GET",
    "headers": {
        "Accept": "application/json, text/plain, */*",
        "Content-Type": "application/json"
    }
})
    .then((res) => res.json())
    .then(console.log)
    .catch(console.error.bind(console));
```

### List Study Participants

```bash
curl -X "GET" "http://localhost:8080/api/studies/alpha/participants" \
     -H 'Accept: application/json, text/plain, */*' \
     -H 'Content-Type: application/json'
```

```javascript
// Study Participants List (GET http://localhost:8080/api/studies/alpha/participants)
await fetch("http://localhost:8080/api/studies/alpha/participants", {
    "method": "GET",
    "headers": {
        "Accept": "application/json, text/plain, */*",
        "Content-Type": "application/json"
    }
})
    .then((res) => res.json())
    .then(console.log)
    .catch(console.error.bind(console));
```

### Health Check

```bash
curl -X "GET" "http://localhost:8080/ping"
```

## Run Locally

```bash
AS_OF=2026-10-21 go run ./cmd/rest --listen=:8080 --seed-dir=../seed --dbg
```
