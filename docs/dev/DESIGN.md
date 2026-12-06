# arrgo — diseño

Fuente de verdad del proyecto. Si algo del código contradice este documento, manda este documento; si este documento está mal, se corrige aquí y se anota en `docs/dev/DECISIONS.md`.

## 1. Objetivo y alcance

Aplicación web en Go, un solo binario, que sustituye a Sonarr, Radarr, Lidarr, Readarr, Prowlarr y Unpackerr, con Telegram (canales públicos y privados) como fuente nativa.

- Tipos de medio: películas, series, música, libros. Cada uno es un plugin del core (`MediaKind`).
- Multiusuario (grupo de amigos en una instancia): roles `admin`, `user`, `viewer`.
- Persistencia: solo SQLite. Ningún servicio de base de datos aparte.
- Imágenes: solo referencias (URL o path del proveedor). Nunca se guardan bytes de imágenes.
- Fuera del binario solo va **trawl** (sidecar) para Cloudflare y captchas.
- Referencia de código para leer: Replacearr (Go, MIT), Sonarr/Radarr (lógica de parser y decisión; GPL: leer, no copiar código).

## 2. Stack

| Pieza | Elección |
| --- | --- |
| Lenguaje | Go 1.24+, `CGO_ENABLED=0` |
| Web | Echo v5 (`github.com/labstack/echo/v5`), handlers `func(c *echo.Context) error` |
| Sesiones | `github.com/alexedwards/scs/v2`, store propio sobre `app.db` (`internal/web/sessionstore.go`) |
| Vistas | templ (`github.com/a-h/templ`) + HTMX; SSE para datos en vivo. **Sin CSS ni diseño** por ahora |
| SQLite | `modernc.org/sqlite` (sin cgo), WAL, un escritor por DB |
| Config | YAML (`gopkg.in/yaml.v3`) en `/config/config.yaml` |
| Contraseñas | argon2id (`golang.org/x/crypto/argon2`) |
| Telegram | `github.com/gotd/td` (MTProto, cuenta de usuario) |
| Descompresión | `golift.io/xtractr` (rar, 7z, zip, iso; Go puro) |
| HTTP con huella de navegador | `github.com/bogdanfinn/tls-client` |
| Reto Cloudflare | trawl `ghcr.io/germondai/trawl`, API compatible FlareSolverr en `http://trawl:8191/v1` |
| Probe de vídeo | `ffprobe` (paquete ffmpeg en la imagen) |
| Logs | `log/slog` |

## 3. Arquitectura

Flujo: **Fuentes → Pollers y parser → index.db → Decisor → Router de descargas → Clientes → Post-proceso → /data/media → Media servers.**

Interfaces del core (`internal/core/interfaces.go`): `Source`, `IndexRepo`, `Parser`, `Decider`, `Downloader`, `Step`, `MetadataProvider`, `MediaServer`, `Notifier`, `Fetcher`. El core no conoce tipos de medio concretos.

## 4. Workflow de una descarga

Disparadores:
- Pasivo: pollers por fuente cada X minutos; updates push de Telegram.
- Activo: al añadir un item, por backlog, por upgrade bajo el cutoff.
- Manual: búsqueda interactiva desde la web.

Fases:
1. **Encontrar**: candidatos del índice local (búsqueda activa Torznab `t=search` solo para backlog) → parser → match con la biblioteca → decisor (rechazos + perfil) → mejor release.
2. **Descargar**: router por esquema de `SourceRef`: `magnet:`/torrent → qBittorrent; nzb → SABnzbd/NZBGet; `tg://<channel_id>/<msg_id>` → Telegram nativo; `http(s)` → descarga directa con reanudación. Seguimiento, detección de estancadas y fallos.
3. **Procesar** (lista configurable de `Step`, igual para todas las fuentes): verify → unpack → re-match de los ficheros reales → ffprobe → import (hardlink si mismo FS, si no copia; rename con plantilla) → extras → notify (media servers + notificaciones) → cleanup (borrar extraídos; torrent: sembrar hasta ratio/tiempo).

Fallo en cualquier fase → blocklist de la release → vuelta a la fase 1 con el siguiente candidato.

Estados (persistidos en `jobs`, idempotentes, se retoman tras reinicio):
```
wanted → searching → grabbed → downloading → downloaded → verifying → unpacking → importing → imported
cualquier estado no final → failed → wanted
```

## 5. Fuentes e indexado

- Todo se normaliza a `core.Item` y se guarda en `index.db`. Las búsquedas van contra el índice local.
- Poller por fuente: intervalo propio, cursor (último guid/fecha/msg_id) en `source_cursors`, dedupe por `(source_id, guid)`, parseo al indexar (`parsed_ver` para re-parsear), backoff exponencial, respetar `Retry-After` y FloodWait. Al arrancar: búsqueda de recuperación.
- Tras indexar: evento "items nuevos" → el decisor mira los `wanted`.
- Retención configurable de items que no encajan con nada.
- Torznab/Newznab ya son RSS 2.0 con extensiones.
- **Telegram**: cuenta de usuario por MTProto (los canales privados solo funcionan así). Historial completo la primera vez, después updates push y poll de respaldo. El `access_hash` es por cuenta: nunca se comparte. Ficheros >2 GB llegan partidos (`.7z.001`, `.partN.rar`).
- **HTTP**: nivel 1 tls-client con perfil Chrome; si `fetch.Challenged()` detecta reto → trawl. Cookies + UA por dominio en `cache.db` (`fetch_sessions`), reutilizadas con la misma IP y UA.

## 6. Datos

Volúmenes:
```
/config   config.yaml, db/{app,index,cache}.db, meta/meta-<proveedor>.db,
          telegram/<cuenta>.session, keys/, packs/{incoming,outgoing}, backups/, logs/
/data     downloads/{torrent,usenet,telegram,http}, media/{movies,tv,music,books}, .tmp/unpack, .recycle
```
`/data` es un solo mount (hardlinks). Los clientes de descarga ven la misma ruta `/data`.

| DB | Contenido | Backup |
| --- | --- | --- |
| app.db | config, usuarios, sesiones, biblioteca, perfiles, jobs, historial, blocklist, peticiones | crítica, `VACUUM INTO` diario |
| index.db | items de todas las fuentes + FTS5 | regenerable |
| cache.db | respuestas de API, sesiones de fetch | desechable |
| meta-<proveedor>.db | metadata importada de packs, solo lectura | regenerable |

Reglas SQLite: WAL, `synchronous=NORMAL`, `busy_timeout=5000`, `foreign_keys=ON`; conexión de escritura `MaxOpenConns=1`; pool de lectura aparte; inserts en lotes (~1000/tx); migraciones embebidas en `internal/store/migrations/<db>/NNNN_*.sql`.

### Packs de índice
- `tar.zst` con `manifest.json` + `items.ndjson`; firma ed25519 del manifest (`internal/pack`). Nunca se comparte el `.db`.
- Completo + deltas por rango de msg_id. Al importar, el cursor de la fuente salta a `to`.
- Verificación: firma (TOFU por publicador en `publishers`) + muestreo de N mensajes por MTProto (nombre y tamaño) antes de fusionar. Staging antes de `index.db`.
- Distribución: subidos al propio canal con `#arrgo-index` (el poller los detecta), URL o subida manual.

### Packs de metadata (grupo de amigos)
- Mismo binario en `mode: metanode`; cada amigo mantiene un proveedor y publica packs lite firmados + deltas diarios.
- TMDB (IDs diarios + API + `/changes`), MusicBrainz (dump + replicación), Open Library (dump mensual), IMDb TSV + Wikidata (cruce de IDs).
- Resolución: `meta-*.db` → `cache.db` → API en vivo.

## 7. Calidades

Perfil = lista ordenada (menor → mayor) + `min`, `max`, `cutoff` (por defecto `max`), `upgrades`. Implementado en `internal/quality` con tests.
- Sin fichero: vale cualquier calidad en `[min, max]`.
- Upgrade solo si la candidata es estrictamente mayor y ≤ max, y la actual no llegó al cutoff. Misma calidad: solo PROPER/REPACK.
- Escalas: vídeo (fuente + resolución), música `MP3-192 < MP3-320 < FLAC < FLAC-24bit`, libros `pdf < mobi < azw3 < epub`.
- Extras: límites de tamaño (MB/min) por calidad, delay antes de bajar la mínima, verificación real con ffprobe (si miente → calidad real + blocklist), puntuación de desempate (idioma, códec, grupo).

## 8. Biblioteca y escaneo

1. Walk de carpetas raíz (solo `stat`), saltando carpetas ocultas.
2. Diff contra `library_files` (nuevo, cambiado, borrado, igual).
3. Parse + match de lo nuevo; exacto si la carpeta lleva ID (`Dune (2021) {tmdb-438631}`).
4. ffprobe en segundo plano.
5. Estado: tengo, falta (`wanted_missing`), mejorable (bajo cutoff), sin mapear.

Cuándo: al arrancar, cada N horas, tras cada import (solo esa carpeta), fsnotify si `scan.watch` (no en NFS/SMB). El escaneo nunca toca ficheros; mover/renombrar solo con "organizar" y vista previa. Hash parcial (primer + último MB) para detectar movidos. Plantillas de nombre con ID de proveedor.

## 9. Aplicación web

- Echo v5: Recover, RequestLogger, Secure, Gzip, CSRF (`form:_csrf,header:X-CSRF-Token`; HTMX lo envía con `hx-headers`).
- `/setup` (solo sin usuarios, crea admin), `/login`, `/logout` (cookie HttpOnly, SameSite=Lax, Secure si `secure_cookie`), token de sesión renovado al entrar.
- `/` y fragmentos `/ui/*` con sesión; `/settings` solo admin; `/events` SSE.
- `/api/v1/*` con `X-Api-Key` (token por usuario, se guarda su sha256).
- Pantallas: biblioteca por tipo con filtros; buscar y añadir; búsqueda interactiva; pendientes; cola en vivo; historial; blocklist; peticiones; ajustes (perfiles, carpetas raíz, fuentes, clientes, media servers, usuarios, tokens, packs, health).
- Limitador de intentos de login por IP. Más adelante: login por cabecera de proxy (Authelia/Authentik).
- **Sin diseño**: HTML semántico sin CSS ni clases de estilo. El diseño se hará aparte.

## 10. Extras de Sonarr/Radarr y media servers

Media servers (paso `notify`, escaneo parcial por ruta, mapeo de rutas por servidor, agrupar avisos de una carpeta en ventana de ~30 s):
- Plex: `GET /library/sections` para mapear ruta→sección y `GET /library/sections/{id}/refresh?path=<ruta>` con `X-Plex-Token`.
- Jellyfin/Emby: `POST /Library/Media/Updated` con `{"Updates":[{"Path":"<ruta>","UpdateType":"scan"}]}` y `X-MediaBrowser-Token`.
- Kodi: JSON-RPC `VideoLibrary.Scan` con directorio.

Funciones: monitorización por opciones (series: todo/futuros/faltantes/primera/última temporada; pelis: disponibilidad mínima), tipos de serie (estándar, diaria, anime), tags, mapeo de rutas remotas, papelera (`/data/.recycle`), notificaciones (Telegram, Discord, ntfy, Gotify, email, webhook, script) por evento, health checks, backups, import manual, siembra, listas de importación y exclusión, calendario + iCal, `.nfo` Kodi (off por defecto), Newznab propio, peticiones de usuarios con aprobación.

## 11. Iteraciones

Cada una termina usable de punta a punta, con tests y criterio de "listo".

| # | Iteración | Listo cuando |
| --- | --- | --- |
| 0 | Esqueleto (hecho, sin compilar la parte con dependencias) | `make test` pasa |
| 1 | Web base: usuarios, tokens, ajustes de perfiles y carpetas, SSE, limitador de login | Dos usuarios con roles distintos ven solo lo suyo |
| 2 | Pelis: TMDB en vivo + caché, Torznab + poller, parser de pelis, decisor, qBittorrent, import, notify Jellyfin/Plex, pantallas buscar/añadir/cola | Añadir una peli en la web y que aparezca en Jellyfin sin tocar nada |
| 3 | Biblioteca: escaneo incremental, vistas tengo/falta/mejorable/sin mapear, import manual | Una biblioteca existente se importa y se ve qué falta |
| 4 | Robustez: xtractr, tls-client + trawl, blocklist y reintento, health, notificaciones, backups | Una release en RAR se importa; un indexer con Cloudflare responde |
| 5 | Telegram: login de cuenta desde la web, indexer MTProto, downloader nativo | Un canal privado se indexa y una peli se descarga desde él |
| 6 | Series: modelo, parser SxxEyy y packs, monitorización, diaria y anime | Una temporada completa se descarga e importa por episodio |
| 7 | Peticiones de usuarios | Un `user` pide, el admin aprueba y se descarga |
| 8 | Packs de índice | Export en una instancia, import verificado en otra |
| 9 | Metanode + packs de metadata | Una instancia resuelve pelis sin llamar a TMDB |
| 10 | Música (MusicBrainz) y libros (Open Library) | Un álbum y un libro de punta a punta |
| 11 | Extras de la sección 10 | Cada extra con su test |
