<p align="center">
  <img src="client/public/logo.svg" width="72" alt="KatanaID logo" />
</p>

<h1 align="center">KatanaID</h1>
<p align="center">Messy text in. Clean JSON out.</p>

<p align="center">
  <a href="https://katanaid.com">katanaid.com</a> ·
  <a href="https://docs.katanaid.com">Docs</a>
</p>

---

KatanaID is a normalization API for Vietnamese and English text. You send a string the way a person typed it and get back structured JSON you can store, compare and query.

The first preset is dates and times: "thứ 2 tuần sau lúc 3h chiều" or "next Fri 3pm" resolved against a reference time and time zone.

> Status: the API is being built. The site's playground runs on sample responses until the server side is ready.

## Presets

| Preset | Example input | Output | Status |
|---|---|---|---|
| `datetime` | `15h30 thứ 6` | `2026-12-18T15:30:00+07:00` | First |
| `address_vn` | `12 Nguyễn Huệ, P. Bến Nghé, Q.1` | street, ward, province (post-2025 provinces) | Planned |
| `phone` | `0912 345 678` | `+84912345678` | Planned |
| `money` | `5 triệu rưỡi` | `5500000` VND | Planned |
| `entity` | `vinamilk jsc` | one company record | Planned |

## API

Every preset shares one request and response shape:

```bash
curl https://api.katanaid.com/v1/normalize/datetime \
  -H "Authorization: Bearer $KATANA_KEY" \
  -d '{"input": "15h30 thứ 6", "context": {"timezone": "Asia/Ho_Chi_Minh"}}'
```

The contract is in [`server/api/openapi.yaml`](server/api/openapi.yaml) and the reasoning behind it in [`server/api/DESIGN.md`](server/api/DESIGN.md).

## Tech Stack

- **Frontend:** React, TypeScript, Vite, Tailwind CSS, TanStack Query
- **Backend:** Go, chi
- **Database:** PostgreSQL

## Development & Contribution

We're open to contributions — reach out via khiem@sukaseven.com or tran3ah@mail.uc.edu to get involved.

### Prerequisites

- Node.js 24+
- Go 1.25+
- PostgreSQL

### Backend

```bash
cd server
cp .env.example .env  # configure DB_URL, PORT, RESEND_API_KEY, ALLOWED_ORIGINS
go run ./cmd/server
```

Tests that need a database are skipped unless `TEST_DB_URL` points at a disposable one:

```bash
createdb katana_test
TEST_DB_URL="postgres://localhost:5432/katana_test?sslmode=disable" go test ./...
```

### Frontend

```bash
cd client
cp .env.example .env  # configure VITE_API_URL
pnpm install
pnpm dev
```

The frontend runs on `http://localhost:5173`, the backend on `http://localhost:8080`.

## Contributors

<a href="https://github.com/trnahnh"><img src="https://github.com/trnahnh.png" width="56" height="56" style="border-radius:50%" alt="Anh Tran" /></a>
<a href="https://github.com/suka712"><img src="https://github.com/suka712.png" width="56" height="56" style="border-radius:50%" alt="Khiem Nguyen" /></a>

[Anh Tran](https://github.com/trnahnh) & [Khiem Nguyen](https://github.com/suka712)
