<div align="center">

# imgfix-go

**Lightweight, zero-dependency Go serverless API for AI image enhancement, lossless resize, background cutout, and text/logo removal on Vercel.**

[![Go](https://img.shields.io/badge/Go-1.24+-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
[![Vercel](https://img.shields.io/badge/Deploy-Vercel-000000?style=flat-square&logo=vercel&logoColor=white)](https://vercel.com/)
[![OpenAPI](https://img.shields.io/badge/OpenAPI-3.1.0-6BA539?style=flat-square&logo=openapiinitiative&logoColor=white)](/api/openapi.json)
[![Scalar](https://img.shields.io/badge/Docs-Scalar-18181B?style=flat-square)](/api/docs)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg?style=flat-square)](LICENSE)

[Endpoints](#endpoints) · [How It Works](#how-it-works) · [Providers](#providers) · [Tech Stack](#tech-stack) · [Deploy](#deployment)

</div>

---

## Overview

`imgfix-go` is an image-only HTTP API written purely with the Go standard library (zero third-party runtime dependencies). It wraps two Meitu-powered cloud imaging backends behind a unified async REST interface, ready to deploy on **Vercel Serverless Functions** with built-in interactive **Scalar** documentation at `/`.

## Providers

| Provider | Upstream Host | Capabilities | Mode |
|---|---|---|---|
| **X-Design** *(formerly Zawa)* | `api.posters.meitu.com` | Image enhancement (`hd`, `ultra`, `portrait`, `uhd`), lossless resize/super-resolution, automatic text/watermark removal, logo detection/removal, background cutout (RGBA PNG) | Async polling (cutout is immediate) |
| **Wink (Photo)** | `vesdk.meitu.com` | Photo AI repair (`type=23`): quality enhancement (levels 1–3), super-resolution, denoise, color enhance, night enhance | Async polling |
| **Meitu Upload Storage** | `strategy.app.meitudata.com` | Shared upload policy flow (`vesdk-wink-photo`) routing media to **Qiniu** multipart upload with **Aliyun OSS SigV4** fallback | Synchronous |

## Tech Stack

- **Runtime:** Go 1.24+ (`net/http`, `crypto/md5`, `crypto/hmac`, `crypto/sha256`, `mime/multipart`, `encoding/json`)
- **Dependencies:** None (100% Go standard library)
- **Platform:** Vercel Serverless Functions (single `api/index.go` entrypoint using `http.ServeMux`)
- **Documentation:** OpenAPI 3.1.0 (`/api/openapi.json`) rendered interactively via [Scalar](https://scalar.com/) CDN (`/api/docs` and `/`)

## How It Works

Cloud image workers on Meitu's infrastructure require sources to reside on Meitu's own storage; third-party URLs are either rejected (`21202`) or left queued indefinitely (`29901`). Because serverless functions enforce strict execution timeouts, enhancement jobs follow a two-step async pattern.

```mermaid
flowchart LR
    Client["Client"] -->|"1. POST /api/... (url or file)"| API["imgfix-go (Vercel)"]
    API -->|"2. Ensure Meitu URL"| Policy["strategy.app.meitudata.com\nupload/policy"]
    Policy -->|"Qiniu / OSS SigV4"| Storage["Meitu Storage"]
    API -->|"3. Signed request (MD5 nibble-swap)"| Provider["X-Design / Wink API"]
    Provider -->|"4. msg_id"| API
    API -->|"5. { ok, status: processing, msg_id }"| Client
    Client -->|"6. GET /api/.../status?id=msg_id"| API
    API -->|"7. Poll upstream"| Provider
    Provider -->|"8. Result URL"| Client
```

### Request Signing

Both providers verify requests using the native `libnativeff.so` signing scheme:

```text
payload = path + sort(param_values).join("") + secret(client_id) + sigTime_ms
sig     = md5(payload) with each byte's hex nibbles swapped
```

Requests include `sig`, `sigTime`, and `sigVersion=1.2`. All 108 `client_id -> secret` mappings are embedded in `pkg/meitu/sig.go`.

### Project Structure

```text
.
├── api/
│   └── index.go          # Vercel serverless entrypoint, HTTP routes, Scalar docs & OpenAPI spec
├── pkg/
│   └── meitu/
│       ├── sig.go        # MD5 nibble-swap request signer & secret table
│       ├── upload.go     # Upload policy, Qiniu multipart, Aliyun OSS SigV4 & EnsureMeituURL
│       ├── zawa.go       # X-Design (api.posters.meitu.com) client
│       ├── wink.go       # Wink photo (vesdk.meitu.com, type=23) client
│       └── meitu_test.go # Unit tests
├── go.mod
└── vercel.json           # Routes / -> /api/docs and /api/* -> /api/index.go
```

## Endpoints

| Method | Path | Description |
|---|---|---|
| `GET` | `/` or `/api/docs` | Interactive Scalar API documentation |
| `GET` | `/api/openapi.json` | OpenAPI 3.1.0 specification |
| `GET` | `/api/health` | Service health check and endpoint list |
| `POST` | `/api/upload` | Upload image (`multipart/form-data` `file` or JSON `{"url"}`) to Meitu storage |
| `POST` | `/api/xdesign/enhance` | X-Design enhance (`gear`: `hd` \| `ultra` \| `portrait` \| `uhd`, optional `width`/`height`/`png`) |
| `POST` | `/api/xdesign/resize` | X-Design lossless resize / super-resolution (`url`, `width`, `height`) |
| `POST` | `/api/xdesign/remove-text` | X-Design automatic text or watermark removal (`target`: `text` \| `watermark`) |
| `POST` | `/api/xdesign/remove-logo` | X-Design logo detection and removal (`inpaint`: `true` \| `false`) |
| `POST` | `/api/xdesign/cutout` | X-Design immediate background removal (returns RGBA PNG URL) |
| `GET` | `/api/xdesign/status?id=<msg_id>` | Poll X-Design task status |
| `POST` | `/api/wink/hd` | Wink photo AI repair (`level`: `1` \| `2` \| `3` or `ops`: `["quality:1","denoise:2"]`) |
| `GET` | `/api/wink/status?id=<msg_id>` | Poll Wink task status |

> **Note:** Direct file uploads to Vercel Serverless Functions are subject to Vercel's 4.5 MB request body limit. For larger images, pass a public image `url` in JSON — the API will fetch and re-upload it to Meitu storage automatically.

### Quick Example

```bash
# 1. Submit an X-Design UHD enhancement job
curl -X POST https://<your-app>.vercel.app/api/xdesign/enhance \
  -H "Content-Type: application/json" \
  -d '{"url": "https://example.com/photo.jpg", "gear": "uhd", "width": 720, "height": 720}'

# Response:
# { "ok": true, "provider": "xdesign", "status": "processing", "msg_id": "abc123..." }

# 2. Poll until status is "done"
curl "https://<your-app>.vercel.app/api/xdesign/status?id=abc123..."

# Response:
# { "ok": true, "provider": "xdesign", "status": "done", "url": "https://..." }
```

## Testing

```bash
go test -v ./...
go build ./...
```

## Deployment

Deploy directly to [Vercel](https://vercel.com/):

1. Push this repository to GitHub.
2. Import the repository in Vercel — Go and `vercel.json` are detected automatically.
3. Open `https://<your-app>.vercel.app/` to browse and test every endpoint with Scalar.

Or via the Vercel CLI:

```bash
vercel --prod
```

## Disclaimer

This project is provided for research and interoperability purposes only. It interacts with third-party production services without an account — use it responsibly and respect the respective providers' terms of service.

## Credits & Attribution

`imgfix-go` is a Go port and serverless wrapper built upon the original reverse-engineering research and open-source protocol implementations by **Nixel ([ValdazGT](https://github.com/ValdazGT))**:

| Project | Role | License |
|---|---|---|
| [ValdazGT/wink-hd](https://github.com/ValdazGT/wink-hd) | `vesdk.meitu.com` protocol, `libnativeff.so` request signer, secret table, and upload flow | MIT |
| [ValdazGT/zawa-hd](https://github.com/ValdazGT/zawa-hd) | `api.posters.meitu.com` (X-Design / Zawa) cloud image endpoints and task schemas | MIT |

> All protocol research credits belong to the original author. This repository only reimplements the image-only paths in Go (stdlib) for deployment on Vercel with interactive OpenAPI / Swagger UI documentation.

## License

Released under the [MIT License](LICENSE).
