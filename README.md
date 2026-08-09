<p align="center">
  <img src="client/public/logo.svg" width="72" alt="KatanaID logo" />
</p>

<h1 align="center">KatanaID</h1>
<p align="center">Find the perfect name for your next project. Everywhere.</p>

<p align="center">
  <a href="https://katanaid.com">katanaid.com</a> ·
  <a href="https://docs.katanaid.com">Docs</a>
</p>

<p align="center">
  <img src="landing_page.png" alt="KatanaID landing page" width="820" />
</p>

---

Naming a project usually means opening fifteen tabs — a domain registrar, GitHub, npm, Reddit, a couple of "is this taken" searches — and cross-referencing all of it by hand. KatanaID does that in one pass: describe what you're building, and it checks availability everywhere that matters.

## Features

- **Generate the perfect name** — describe your idea and get brand name candidates that are memorable, available, and ready to claim.
- **Domain availability** — check `.com`, `.dev`, `.io`, and dozens more TLDs instantly.
- **Social handles** — X, Instagram, TikTok, and Reddit handle availability in one shot.
- **Search presence** — see how crowded a name is on Google, the App Store, and Play Store before you commit to it.
- **Summary report** — a shareable comparison of every check — availability, conflicts, and top picks — for your team.

### How it works

1. **Describe your idea** — one sentence is enough, no forms.
2. **Pick a name** — get options that are memorable and likely free.
3. **Check everywhere** — domains, handles, and search results confirmed at once.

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
