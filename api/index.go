// Package handler provides the Vercel Go Serverless HTTP entrypoint for api-hd.
// Supports image-only HD enhancement, resize, cutout, text/logo removal (Zawa)
// and Wink photo AI repair (type=23) via async submit + status polling.
//
// Author: Azrial Galih Prasetyo
// Instagram: @al.sebirumatahari_
// Telegram: @sbmshop
package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"api-hd/pkg/meitu"
)

var (
	httpClient = &http.Client{Timeout: 45 * time.Second}
	mux        = buildMux()
)

func buildMux() *http.ServeMux {
	m := http.NewServeMux()
	m.HandleFunc("GET /", handleDocs)
	m.HandleFunc("GET /api/index.go", handleDocs)
	m.HandleFunc("GET /api/health", handleHealth)
	m.HandleFunc("GET /api/docs", handleDocs)
	m.HandleFunc("GET /api/openapi.json", handleOpenAPI)
	m.HandleFunc("POST /api/upload", handleUpload)

	// X-Design (api.posters.meitu.com)
	m.HandleFunc("POST /api/xdesign/enhance", handleZawaEnhance)
	m.HandleFunc("POST /api/xdesign/resize", handleZawaResize)
	m.HandleFunc("POST /api/xdesign/remove-text", handleZawaRemoveText)
	m.HandleFunc("POST /api/xdesign/remove-logo", handleZawaRemoveLogo)
	m.HandleFunc("POST /api/xdesign/cutout", handleZawaCutout)
	m.HandleFunc("GET /api/xdesign/status", handleZawaStatus)

	// Wink Photo (vesdk.meitu.com, type=23)
	m.HandleFunc("POST /api/wink/hd", handleWinkHD)
	m.HandleFunc("GET /api/wink/status", handleWinkStatus)
	return m
}

// Handler is the entrypoint invoked by Vercel's Go runtime.
func Handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	mux.ServeHTTP(w, r)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, where, msg string) {
	writeJSON(w, status, map[string]any{
		"ok":    false,
		"where": where,
		"error": msg,
	})
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	return dec.Decode(dst)
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"service": "imgfix-go (Go, image-only)",
		"docs":    "/",
		"endpoints": []string{
			"GET  /api/docs",
			"GET  /api/openapi.json",
			"POST /api/upload",
			"POST /api/xdesign/enhance",
			"POST /api/xdesign/resize",
			"POST /api/xdesign/remove-text",
			"POST /api/xdesign/remove-logo",
			"POST /api/xdesign/cutout",
			"GET  /api/xdesign/status?id=<msg_id>",
			"POST /api/wink/hd",
			"GET  /api/wink/status?id=<msg_id>",
		},
	})
}

const scalarHTML = `<!doctype html>
<html>
<head>
  <title>imgfix-go API Docs</title>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css" />
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
  <script>
    window.onload = () => {
      SwaggerUIBundle({
        url: '/api/openapi.json',
        dom_id: '#swagger-ui',
        tryItOutEnabled: true
      });
    };
  </script>
</body>
</html>`

const openAPISpec = `{
  "openapi": "3.1.0",
  "info": {
    "title": "imgfix-go",
    "version": "1.0.0",
    "description": "Image-only HD enhancement, resize, cutout, text/logo removal (X-Design) and Wink photo AI repair API on Vercel (Go)."
  },
  "tags": [
    { "name": "System", "description": "Health check and media upload" },
    { "name": "X-Design", "description": "X-Design (api.posters.meitu.com) image features" },
    { "name": "Wink", "description": "Wink (vesdk.meitu.com) photo AI repair" }
  ],
  "paths": {
    "/api/health": {
      "get": { "tags": ["System"], "summary": "Health check", "responses": { "200": { "description": "OK" } } }
    },
    "/api/upload": {
      "post": {
        "tags": ["System"],
        "summary": "Upload image to Meitu storage",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "type": "object", "required": ["url"], "properties": { "url": { "type": "string", "example": "https://example.com/photo.jpg" } } }
            },
            "multipart/form-data": {
              "schema": { "type": "object", "required": ["file"], "properties": { "file": { "type": "string", "format": "binary" } } }
            }
          }
        },
        "responses": { "200": { "description": "Uploaded URL" } }
      }
    },
    "/api/xdesign/enhance": {
      "post": {
        "tags": ["X-Design"],
        "summary": "Enhance image (X-Design)",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["url"],
                "properties": {
                  "url": { "type": "string", "example": "https://example.com/photo.jpg" },
                  "gear": { "type": "string", "enum": ["hd", "ultra", "portrait", "uhd"], "default": "hd" },
                  "width": { "type": "integer", "description": "Required for uhd" },
                  "height": { "type": "integer", "description": "Required for uhd" },
                  "png": { "type": "boolean", "default": false }
                }
              }
            }
          }
        },
        "responses": { "200": { "description": "Task submitted (msg_id)" } }
      }
    },
    "/api/xdesign/resize": {
      "post": {
        "tags": ["X-Design"],
        "summary": "Lossless resize / super-resolution (X-Design)",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["url", "width", "height"],
                "properties": {
                  "url": { "type": "string" },
                  "width": { "type": "integer", "example": 1600 },
                  "height": { "type": "integer", "example": 1600 },
                  "downscale": { "type": "boolean", "default": false },
                  "png": { "type": "boolean", "default": false }
                }
              }
            }
          }
        },
        "responses": { "200": { "description": "Task submitted (msg_id)" } }
      }
    },
    "/api/xdesign/remove-text": {
      "post": {
        "tags": ["X-Design"],
        "summary": "Remove text or watermark (X-Design)",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["url"],
                "properties": {
                  "url": { "type": "string" },
                  "target": { "type": "string", "enum": ["text", "watermark"], "default": "text" }
                }
              }
            }
          }
        },
        "responses": { "200": { "description": "Task submitted (msg_id)" } }
      }
    },
    "/api/xdesign/remove-logo": {
      "post": {
        "tags": ["X-Design"],
        "summary": "Remove logo (X-Design)",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["url"],
                "properties": {
                  "url": { "type": "string" },
                  "inpaint": { "type": "boolean", "default": true }
                }
              }
            }
          }
        },
        "responses": { "200": { "description": "Task submitted (msg_id)" } }
      }
    },
    "/api/xdesign/cutout": {
      "post": {
        "tags": ["X-Design"],
        "summary": "Remove background immediately (X-Design)",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["url"],
                "properties": {
                  "url": { "type": "string" },
                  "variant": { "type": "string", "enum": ["1", "2c"], "default": "1" }
                }
              }
            }
          }
        },
        "responses": { "200": { "description": "Immediate RGBA PNG result URL" } }
      }
    },
    "/api/xdesign/status": {
      "get": {
        "tags": ["X-Design"],
        "summary": "Poll X-Design task status",
        "parameters": [{ "name": "id", "in": "query", "required": true, "schema": { "type": "string" } }],
        "responses": { "200": { "description": "Task status and result URL when done" } }
      }
    },
    "/api/wink/hd": {
      "post": {
        "tags": ["Wink"],
        "summary": "Enhance photo (Wink type=23)",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["url"],
                "properties": {
                  "url": { "type": "string" },
                  "level": { "type": "integer", "enum": [1, 2, 3], "default": 1 },
                  "ops": { "type": "array", "items": { "type": "string" }, "example": ["quality:1"] },
                  "gid": { "type": "string" }
                }
              }
            }
          }
        },
        "responses": { "200": { "description": "Task submitted (msg_id)" } }
      }
    },
    "/api/wink/status": {
      "get": {
        "tags": ["Wink"],
        "summary": "Poll Wink task status",
        "parameters": [{ "name": "id", "in": "query", "required": true, "schema": { "type": "string" } }],
        "responses": { "200": { "description": "Task status and result URL when done" } }
      }
    }
  }
}`

func handleDocs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, scalarHTML)
}

func handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, openAPISpec)
}

func handleUpload(w http.ResponseWriter, r *http.Request) {
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "api/upload", "invalid multipart form: "+err.Error())
			return
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "api/upload", "missing 'file' field: "+err.Error())
			return
		}
		defer file.Close()
		data, err := io.ReadAll(file)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "api/upload", "read file failed: "+err.Error())
			return
		}
		res, err := meitu.UploadPhoto(httpClient, data, hdr.Filename)
		if err != nil {
			writeErr(w, http.StatusBadGateway, "api/upload", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "url": res.URL, "storage": res.Storage})
		return
	}

	var req struct {
		URL string `json:"url"`
	}
	if err := decodeJSON(r, &req); err != nil || req.URL == "" {
		writeErr(w, http.StatusBadRequest, "api/upload", "provide multipart 'file' or JSON {\"url\":\"...\"}")
		return
	}
	meituURL, err := meitu.EnsureMeituURL(httpClient, req.URL)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "api/upload", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "url": meituURL})
}

// --- Zawa helpers & handlers ---

func replyZawaTask(w http.ResponseWriter, where string, status int, raw []byte, err error) {
	if err != nil {
		writeErr(w, http.StatusBadGateway, where, err.Error())
		return
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		writeErr(w, http.StatusBadGateway, where, fmt.Sprintf("invalid upstream JSON (HTTP %d): %s", status, string(raw)))
		return
	}
	if ec, ok := body["error_code"].(float64); ok && ec != 0 {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "where": where, "upstream": body})
		return
	}
	if data, ok := body["data"].(map[string]any); ok {
		if msgID, ok := data["msg_id"].(string); ok && msgID != "" {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "provider": "xdesign", "status": "processing", "msg_id": msgID})
			return
		}
	}
	writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "where": where, "upstream": body})
}

func handleZawaEnhance(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL    string `json:"url"`
		Gear   string `json:"gear"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
		PNG    bool   `json:"png"`
	}
	if err := decodeJSON(r, &req); err != nil || req.URL == "" {
		writeErr(w, http.StatusBadRequest, "api/zawa/enhance", "JSON {\"url\":\"...\", \"gear\":\"hd|ultra|portrait|uhd\"} required")
		return
	}
	if req.Gear == "" {
		req.Gear = "hd"
	}
	srcURL, err := meitu.EnsureMeituURL(httpClient, req.URL)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "api/zawa/enhance", err.Error())
		return
	}
	code, raw, err := meitu.NewZawaClient().Enhance(srcURL, req.Gear, req.Width, req.Height, req.PNG)
	replyZawaTask(w, "api/zawa/enhance", code, raw, err)
}

func handleZawaResize(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL       string `json:"url"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
		Downscale bool   `json:"downscale"`
		PNG       bool   `json:"png"`
	}
	if err := decodeJSON(r, &req); err != nil || req.URL == "" || req.Width <= 0 || req.Height <= 0 {
		writeErr(w, http.StatusBadRequest, "api/zawa/resize", "JSON {\"url\":\"...\", \"width\":N, \"height\":N} required")
		return
	}
	srcURL, err := meitu.EnsureMeituURL(httpClient, req.URL)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "api/zawa/resize", err.Error())
		return
	}
	code, raw, err := meitu.NewZawaClient().Resize(srcURL, req.Width, req.Height, req.Downscale, req.PNG)
	replyZawaTask(w, "api/zawa/resize", code, raw, err)
}

func handleZawaRemoveText(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL    string `json:"url"`
		Target string `json:"target"`
	}
	if err := decodeJSON(r, &req); err != nil || req.URL == "" {
		writeErr(w, http.StatusBadRequest, "api/zawa/remove-text", "JSON {\"url\":\"...\", \"target\":\"text|watermark\"} required")
		return
	}
	srcURL, err := meitu.EnsureMeituURL(httpClient, req.URL)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "api/zawa/remove-text", err.Error())
		return
	}
	code, raw, err := meitu.NewZawaClient().RemoveText(srcURL, req.Target)
	replyZawaTask(w, "api/zawa/remove-text", code, raw, err)
}

func handleZawaRemoveLogo(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL     string `json:"url"`
		Inpaint *bool  `json:"inpaint"`
	}
	if err := decodeJSON(r, &req); err != nil || req.URL == "" {
		writeErr(w, http.StatusBadRequest, "api/zawa/remove-logo", "JSON {\"url\":\"...\"} required")
		return
	}
	inpaint := true
	if req.Inpaint != nil {
		inpaint = *req.Inpaint
	}
	srcURL, err := meitu.EnsureMeituURL(httpClient, req.URL)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "api/zawa/remove-logo", err.Error())
		return
	}
	code, raw, err := meitu.NewZawaClient().RemoveLogo(srcURL, inpaint)
	replyZawaTask(w, "api/zawa/remove-logo", code, raw, err)
}

func handleZawaCutout(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL     string `json:"url"`
		Variant string `json:"variant"`
	}
	if err := decodeJSON(r, &req); err != nil || req.URL == "" {
		writeErr(w, http.StatusBadRequest, "api/zawa/cutout", "JSON {\"url\":\"...\"} required")
		return
	}
	srcURL, err := meitu.EnsureMeituURL(httpClient, req.URL)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "api/zawa/cutout", err.Error())
		return
	}
	code, raw, err := meitu.NewZawaClient().Cutout(srcURL, req.Variant)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "api/zawa/cutout", err.Error())
		return
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		writeErr(w, http.StatusBadGateway, "api/zawa/cutout", fmt.Sprintf("invalid JSON (HTTP %d): %s", code, string(raw)))
		return
	}
	if data, ok := body["data"].(map[string]any); ok {
		if list, ok := data["media_info_list"].([]any); ok && len(list) > 0 {
			if item, ok := list[0].(map[string]any); ok {
				writeJSON(w, http.StatusOK, map[string]any{
					"ok":       true,
					"provider": "xdesign",
					"status":   "done",
					"url":      item["media_data"],
					"profiles": item["media_profiles"],
				})
				return
			}
		}
	}
	writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "where": "api/zawa/cutout", "upstream": body})
}

func handleZawaStatus(w http.ResponseWriter, r *http.Request) {
	msgID := r.URL.Query().Get("id")
	if msgID == "" {
		writeErr(w, http.StatusBadRequest, "api/zawa/status", "missing ?id=<msg_id>")
		return
	}
	_, raw, err := meitu.NewZawaClient().Query(msgID)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "api/zawa/status", err.Error())
		return
	}
	var body struct {
		Data struct {
			ErrorCode     int    `json:"error_code"`
			ErrorMsg      string `json:"error_msg"`
			MediaInfoList []struct {
				MediaData     string         `json:"media_data"`
				MediaProfiles map[string]any `json:"media_profiles"`
			} `json:"media_info_list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		writeErr(w, http.StatusBadGateway, "api/zawa/status", "invalid upstream JSON: "+string(raw))
		return
	}
	d := body.Data
	if d.ErrorCode == 0 && len(d.MediaInfoList) > 0 {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"provider": "xdesign",
			"status":   "done",
			"msg_id":   msgID,
			"url":      d.MediaInfoList[0].MediaData,
			"profiles": d.MediaInfoList[0].MediaProfiles,
		})
		return
	}
	if d.ErrorCode == 0 || d.ErrorCode == 29901 || d.ErrorCode == 29902 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "provider": "xdesign", "status": "processing", "msg_id": msgID, "code": d.ErrorCode})
		return
	}
	writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "provider": "xdesign", "status": "failed", "msg_id": msgID, "code": d.ErrorCode, "error": d.ErrorMsg})
}

// --- Wink Photo helpers & handlers ---

func parseOps(raw []string, level int) ([]meitu.PhotoOp, error) {
	if len(raw) == 0 {
		if level <= 0 {
			level = 1
		}
		return []meitu.PhotoOp{{Kind: "quality", Level: level}}, nil
	}
	ops := make([]meitu.PhotoOp, 0, len(raw))
	for _, s := range raw {
		parts := strings.SplitN(s, ":", 2)
		lvl := 1
		if len(parts) == 2 {
			n, err := strconv.Atoi(parts[1])
			if err != nil {
				return nil, fmt.Errorf("invalid op level in %q", s)
			}
			lvl = n
		}
		ops = append(ops, meitu.PhotoOp{Kind: parts[0], Level: lvl})
	}
	return ops, nil
}

func handleWinkHD(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL   string   `json:"url"`
		Level int      `json:"level"`
		Ops   []string `json:"ops"`
		GID   string   `json:"gid"`
	}
	if err := decodeJSON(r, &req); err != nil || req.URL == "" {
		writeErr(w, http.StatusBadRequest, "api/wink/hd", "JSON {\"url\":\"...\", \"level\":1} required")
		return
	}
	ops, err := parseOps(req.Ops, req.Level)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "api/wink/hd", err.Error())
		return
	}
	srcURL, err := meitu.EnsureMeituURL(httpClient, req.URL)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "api/wink/hd", err.Error())
		return
	}
	code, raw, err := meitu.NewWinkClient(req.GID).DeliverPhoto(srcURL, ops)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "api/wink/hd", err.Error())
		return
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		writeErr(w, http.StatusBadGateway, "api/wink/hd", fmt.Sprintf("invalid JSON (HTTP %d): %s", code, string(raw)))
		return
	}
	if msgID, ok := body["msg_id"].(string); ok && msgID != "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "provider": "wink", "status": "processing", "msg_id": msgID})
		return
	}
	if data, ok := body["data"].(map[string]any); ok {
		if msgID, ok := data["msg_id"].(string); ok && msgID != "" {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "provider": "wink", "status": "processing", "msg_id": msgID})
			return
		}
	}
	writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "where": "api/wink/hd", "upstream": body})
}

func handleWinkStatus(w http.ResponseWriter, r *http.Request) {
	msgID := r.URL.Query().Get("id")
	if msgID == "" {
		writeErr(w, http.StatusBadRequest, "api/wink/status", "missing ?id=<msg_id>")
		return
	}
	_, raw, err := meitu.NewWinkClient("").Query(msgID)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "api/wink/status", err.Error())
		return
	}
	var body struct {
		ErrorCode     int    `json:"error_code"`
		ErrorMsg      string `json:"error_msg"`
		MediaInfoList []struct {
			MediaData     string         `json:"media_data"`
			MediaProfiles map[string]any `json:"media_profiles"`
		} `json:"media_info_list"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		writeErr(w, http.StatusBadGateway, "api/wink/status", "invalid upstream JSON: "+string(raw))
		return
	}
	if body.ErrorCode == 0 && len(body.MediaInfoList) > 0 {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"provider": "wink",
			"status":   "done",
			"msg_id":   msgID,
			"url":      body.MediaInfoList[0].MediaData,
			"profiles": body.MediaInfoList[0].MediaProfiles,
		})
		return
	}
	if body.ErrorCode == 0 || body.ErrorCode == 29901 || body.ErrorCode == 29902 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "provider": "wink", "status": "processing", "msg_id": msgID, "code": body.ErrorCode})
		return
	}
	writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "provider": "wink", "status": "failed", "msg_id": msgID, "code": body.ErrorCode, "error": body.ErrorMsg})
}
