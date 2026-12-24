package meitu

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	ZawaBaseURL    = "https://api.posters.meitu.com"
	ZawaSignID     = "6184556633574670337"
	ZawaAppID      = "178"
	ZawaAppVersion = "3.1.0"
	ZawaUA         = "MTSJS-MTXX/" + ZawaAppVersion
)

// EnhanceGears maps friendly gear names to Meitu with_algorithm values.
var EnhanceGears = map[string]string{
	"hd":       "clearness_high",
	"ultra":    "clearness",
	"portrait": "clearness_portrait",
	"uhd":      "ai_super_clear",
}

// ZawaClient talks to api.posters.meitu.com (Zawa / X-Design cloud image API).
type ZawaClient struct {
	Base   string
	SignID string
	HTTP   *http.Client
}

func NewZawaClient() *ZawaClient {
	return &ZawaClient{
		Base:   ZawaBaseURL,
		SignID: ZawaSignID,
		HTTP:   &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *ZawaClient) do(method, path string, params []Pair) (int, []byte, error) {
	cleanPath := strings.TrimPrefix(path, "/")
	signed := SignedParams("/"+cleanPath, params, c.SignID, "", 0)
	qs := encodePairs(signed)

	target := strings.TrimRight(c.Base, "/") + "/" + cleanPath
	var body io.Reader
	if method == http.MethodGet {
		target += "?" + qs
	} else {
		body = strings.NewReader(qs)
	}
	req, err := http.NewRequest(method, target, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", ZawaUA)
	req.Header.Set("MT-User-Agent", ZawaUA)
	req.Header.Set("App-Id", ZawaAppID)
	req.Header.Set("Client-Ogroupid", "0")
	req.Header.Set("Client-OID", "0")
	req.Header.Set("x-mtcc-client", `{"uid":""}`)
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	return resp.StatusCode, raw, err
}

func zawaMediaInfo(imageURL string, width, height int) []map[string]any {
	profiles := map[string]any{"media_data_type": "url"}
	if width > 0 {
		profiles["media_data_width"] = width
	}
	if height > 0 {
		profiles["media_data_height"] = height
	}
	return []map[string]any{
		{"media_data": imageURL, "media_profiles": profiles},
	}
}

// Enhance submits a Zawa image enhancement task (hd | ultra | portrait | uhd).
func (c *ZawaClient) Enhance(imageURL, gear string, width, height int, png bool) (int, []byte, error) {
	alg, ok := EnhanceGears[gear]
	if !ok {
		alg = gear
	}
	if alg == "" {
		return 0, nil, fmt.Errorf("invalid gear %q (use: hd, ultra, portrait, uhd)", gear)
	}
	uhd := alg == "ai_super_clear"
	format := 1
	if png {
		format = 2
	}
	param := map[string]any{
		"rsp_media_type":    "url",
		"save_photo_format": format,
	}
	switch alg {
	case "clearness_high":
		param["ir_mode"] = 0
	case "clearness":
		param["ir_mode"] = 3
	case "clearness_portrait":
		param["ir_mode"] = 4
		param["use_hd_face_opt"] = 1
	default:
		param["ir_mode"] = nil
	}
	if uhd {
		param["create_value"] = 100
		param["resemblance_value"] = 80
		param["custom_size_flag"] = 1
		param["hdr_value"] = 0
	}
	payload, _ := json.Marshal(map[string]any{
		"parameter":       param,
		"media_info_list": zawaMediaInfo(imageURL, width, height),
	})
	fields := []Pair{
		{"with_algorithm", alg},
		{"params", string(payload)},
		{"ticket", ""},
		{"transfer_id", ""},
	}
	if uhd && width > 0 && height > 0 {
		fields = append(fields,
			Pair{"origin_img_width", fmt.Sprintf("%d", width)},
			Pair{"origin_img_height", fmt.Sprintf("%d", height)},
		)
	}
	return c.do(http.MethodPost, "matting/image_restoration.json", fields)
}

// Resize submits a lossless resize / super-resolution task.
func (c *ZawaClient) Resize(imageURL string, width, height int, downscale, png bool) (int, []byte, error) {
	if width <= 0 || height <= 0 {
		return 0, nil, fmt.Errorf("width and height must be positive")
	}
	format := 1
	if png {
		format = 2
	}
	param := map[string]any{
		"rsp_media_type":    "url",
		"ir_mode":           0,
		"sr_mode":           2,
		"max_width":         8000,
		"max_height":        8000,
		"sr_size_w":         width,
		"sr_size_h":         height,
		"save_photo_format": format,
	}
	payload, _ := json.Marshal(map[string]any{
		"parameter":       param,
		"media_info_list": zawaMediaInfo(imageURL, width, height),
	})
	endpoint := "matting/imagesr.json"
	if downscale {
		endpoint = "matting/dldownscaling.json"
	}
	return c.do(http.MethodPost, endpoint, []Pair{
		{"with_method", "async"},
		{"params", string(payload)},
	})
}

// RemoveText submits an automatic text or watermark removal task.
func (c *ZawaClient) RemoveText(imageURL, target string) (int, []byte, error) {
	if target == "" {
		target = "text"
	}
	param := map[string]any{
		"rsp_media_type":    "url",
		"requester":         "design_studio_app",
		"target":            target,
		"automatic":         true,
		"dilated":           true,
		"return_translucent": false,
		"rgb_mask":          false,
	}
	payload, _ := json.Marshal(map[string]any{
		"parameter":       param,
		"media_info_list": zawaMediaInfo(imageURL, 0, 0),
	})
	return c.do(http.MethodPost, "matting/eraser_watermark.json", []Pair{
		{"params", string(payload)},
	})
}

// RemoveLogo submits a logo detection/removal task.
func (c *ZawaClient) RemoveLogo(imageURL string, inpaint bool) (int, []byte, error) {
	param := map[string]any{
		"inpaint":        inpaint,
		"requester":      "design_studio",
		"task":           "logo_seg",
		"userboxes":      []any{},
		"rsp_media_type": "url",
	}
	payload, _ := json.Marshal(map[string]any{
		"parameter":       param,
		"media_info_list": zawaMediaInfo(imageURL, 0, 0),
	})
	return c.do(http.MethodPost, "matting/logo_seg.json", []Pair{
		{"params", string(payload)},
	})
}

// Cutout removes the background immediately (no polling required).
func (c *ZawaClient) Cutout(imageURL, variant string) (int, []byte, error) {
	param := map[string]any{
		"rsp_media_type": "png",
		"nMask":          true,
		"exist_salient":  false,
	}
	payload, _ := json.Marshal(map[string]any{
		"media_info_list": zawaMediaInfo(imageURL, 0, 0),
		"parameter":       param,
	})
	endpoint := "matting/sod.json"
	if variant == "2c" {
		endpoint = "matting/sod_2c.json"
	}
	return c.do(http.MethodPost, endpoint, []Pair{
		{"sod", string(payload)},
	})
}

// Query polls a Zawa task by msg_id.
func (c *ZawaClient) Query(msgID string) (int, []byte, error) {
	return c.do(http.MethodGet, "matting/query.json", []Pair{
		{"msg_id", msgID},
	})
}
