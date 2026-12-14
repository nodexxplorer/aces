# ACES

A management platform for university departments: students, courses, results, attendance, announcements and dues, on the web and on mobile.

One deployment serves several departments. Each has its own accounts and data, and PostgreSQL row-level security stops one department from reading or changing another's.

## What's in the repo

| Folder | What it is | Built with |
|---|---|---|
| [`backend/`](backend/README.md) | REST API and WebSocket server | Go, Gin, PostgreSQL, Redis (optional) |
| [`frontend/`](frontend/README.md) | Staff and student web app (PWA) | React, TypeScript, Vite, React Query, Zustand, Tailwind |
| [`mobile/`](mobile/README.md) | Student app | React Native, Expo |
| [`docs/`](docs/) | Design notes and guides | |

## Engineering decisions worth a look

- **Tenant isolation in the database.** Every tenant table has a row-level security policy, and a request with no department sees no rows. The server refuses to start as a role that could bypass this. See [multi-tenancy](docs/multi-tenancy.md).
- **Verified attendance.** A pilot design for attendance and exam eligibility, including what was wrong with the old approach. See [verified attendance](docs/verified-attendance.md).
- **Automated checks.** GitHub Actions runs Go tests with the race detector, web tests, linting, type checks and builds. See [workflows](.github/workflows).

## Run it locally

You need Docker and Node.js 22.

```bash
git clone https://github.com/nodexxplorer/aces.git
cd aces

# API, database and supporting services
cd backend
export JWT_SECRET="$(openssl rand -hex 32)"
docker compose up -d

# Web app
cd ../frontend
npm ci
cp .env.example .env
npm run dev
```

The API runs on `http://localhost:8080` and the web app on `http://localhost:5173`. To create the first admin, follow the [backend guide](backend/README.md).

## Author

[Fortune Divinewill](https://github.com/nodexxplorer)
