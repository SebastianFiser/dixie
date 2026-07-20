# Minecraft Server Manager

Self-hosted panel pro správu jednoho Minecraft serveru běžícího v Dockeru. Shell instalátor rozjede kontejner (výběr loaderu, verze, kompatibilní pluginy/mody) a nastaví přístupové údaje k webovému UI. Panel pak umožňuje server ovládat (start/stop, RCON příkazy, live logy, whitelist/ban management) z prohlížeče na lokální síti.

## Struktura repa

```
minecraft-server-manager/
├── backend/      # Go API server
├── frontend/     # webové UI
├── installer/    # shell instalátor (styl pi-hole)
├── API.md        # popis API endpointů a architektury
└── README.md
```

## Tech stack

- **Backend:** Go, HTML templates + HTMX
- **Docker komunikace:** Docker SDK for Go
- **Auth:** session cookie
- **Live logy:** WebSocket (`/ws/logs`)

Detailní popis endpointů viz [`API.md`](./API.md).

## Vývoj — backend

```bash
cd backend
go run main.go
```

Server poběží na `localhost:8080` (přesný port viz `main.go`).

## Vývoj — frontend

```bash
cd frontend
# instrukce doplnit podle zvoleného přístupu
```

## Instalace (produkční use-case)

```bash
curl -fsSL https://raw.githubusercontent.com/<user>/<repo>/main/installer/install.sh | bash
```

*(placeholder — upravit až bude instalátor hotový a repo veřejné)*

## Přispívání

- Práce probíhá ve feature branchích (`backend/...`, `frontend/...`), merge přes Pull Request
- Úkoly trackujeme přes GitHub Issues

## Stav projektu

🚧 Ve vývoji — MVP scope viz `API.md`, sekce "Mimo scope MVP".
