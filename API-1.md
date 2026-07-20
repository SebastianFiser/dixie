# Minecraft Server Manager — API & architektura

Scope: jeden panel = jeden Minecraft server (jeden Docker kontejner). Bez podpory více serverů v MVP.

## Rozdělení práce

- **Backend (Go):** Sebastian
- **Frontend:** kamarád
- Komunikace: REST API + JSON, session cookie auth
- Instalace/setup serveru řeší samostatný shell instalátor — **není součástí API**

## Auth

- Session cookie (ne JWT) — jednodušší pro frontend, prohlížeč řeší automaticky
- Frontend volá `fetch()` s `credentials: 'include'`
- Login endpoint nastaví cookie, backend session ověřuje na chráněných routách

```
POST /api/login
  body: { "username": string, "password": string }
  → 200 + set-cookie, nebo 401

POST /api/logout
  → zruší session
```

## Server lifecycle

```
GET /api/server/status
  → {
      "status": "running" | "stopped" | "starting" | "stopping",
      "version": string,
      "loader": "vanilla" | "forge" | "paper" | "fabric",
      "players_online": number,
      "players_max": number,
      "uptime_seconds": number
    }

POST /api/server/start
POST /api/server/stop
POST /api/server/restart
  → { "success": true } nebo chyba se statusem
```

## Příkazy (RCON)

```
POST /api/server/command
  body: { "command": string }
  → { "success": true }
  (výsledek příkazu se propíše do logů, ne do response body)
```

## Logy (live)

```
GET /ws/logs   (WebSocket upgrade)
  → server jednosměrně streamuje nové log řádky jako zprávy
  → čistý text řádek (parsování [INFO]/[WARN]/[ERROR] může přijít později)
```

Poznámka: WebSocket je jen server → klient. Příkazy se posílají zvlášť přes REST (`POST /api/server/command`), ne přes stejný socket. Jednodušší implementace, žádná obousměrná logika v jednom kanálu.

## Whitelist

```
GET    /api/server/whitelist              → seznam hráčů
POST   /api/server/whitelist               body: { "player": string }
DELETE /api/server/whitelist/:player
```

## Ban list

```
GET    /api/server/bans                    → seznam banů
POST   /api/server/bans                     body: { "player": string, "reason": string }
DELETE /api/server/bans/:player
```

## Mimo scope MVP

- Editace `server.properties` přes UI (verze 2)
- Setup/instalační wizard v API (řeší to shell instalátor)
- Podpora více serverů v jednom panelu
