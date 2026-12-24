package meitu

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"time"
)

const (
	WinkBaseURL     = "https://vesdk.meitu.com"
	WinkSignID      = "6363893335161044992"
	WinkWebClientID = "1189857476"
	WinkUA          = "okhttp/4.12.0"
)

// WinkOpType maps operation names to Wink operationList types.
var WinkOpType = map[string]int{
	"quality": 1,
	"super":   2,
	"denoise": 3,
	"color":   4,
	"night":   5,
}

// winkPhotoPolling maps "kind:level" to the photo polling key in quality_ai_params.
var winkPhotoPolling = map[string]int{
	"quality:1": 2,
	"quality:2": 12,
	"quality:3": 24,
	"super:1":   6,
	"super:2":   6,
	"super:3":   6,
	"denoise:1": 10,
	"denoise:2": 10,
	"denoise:3": 10,
	"color:1":   15,
	"night:1":   20,
	"night:2":   20,
}

func randomGID() string {
	n, err := rand.Int(rand.Reader, big.NewInt(9_000_000_000))
	if err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano()%9_000_000_000+1_000_000_000)
	}
	return fmt.Sprintf("%d", n.Int64()+1_000_000_000)
}

// WinkClient talks to vesdk.meitu.com for photo HD / AI repair (type=23).
type WinkClient struct {
	Base     string
	ClientID string
	SignID   string
	GID      string
	HTTP     *http.Client
}

func NewWinkClient(gid string) *WinkClient {
	if gid == "" {
		gid = randomGID()
	}
	return &WinkClient{
		Base:     WinkBaseURL,
		ClientID: WinkWebClientID,
		SignID:   WinkSignID,
		GID:      gid,
		HTTP:     &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *WinkClient) commonParams(extra []Pair) []Pair {
	base := []Pair{
		{"client_id", c.ClientID},
		{"version", "3.22.5"},
		{"vesdk_version", "7.11.4"},
		{"client_language", "zh_CN"},
		{"client_os", "14"},
		{"client_model", "Pixel 6"},
		{"client_network", "wifi"},
		{"client_channel_id", "official"},
		{"invoke_from", "1"},
		{"gid", c.GID},
		{"client_timestamp", fmt.Sprintf("%d", time.Now().UnixMilli())},
	}
	// Dedupe preserving order with caller overrides winning.
	idx := make(map[string]int, len(base)+len(extra))
	out := make([]Pair, 0, len(base)+len(extra))
	for _, p := range append(base, extra...) {
		if i, exists := idx[p.Key]; exists {
			out[i] = p
		} else {
			idx[p.Key] = len(out)
			out = append(out, p)
		}
	}
	return out
}

func (c *WinkClient) do(method, path string, extra []Pair) (int, []byte, error) {
	cleanPath := strings.TrimPrefix(path, "/")
	params := c.commonParams(extra)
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
	req.Header.Set("User-Agent", WinkUA)
	req.Header.Set("MT-User-Agent", "mtxx-3.22.5-Pixel 6-android-14 VESDK/7.11.4 "+WinkUA)
	req.Header.Set("Accept", "application/json")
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

// PhotoOp represents a single Wink photo repair operation (e.g. quality:1).
type PhotoOp struct {
	Kind  string
	Level int
}

// BuildPhotoDelivery builds the delivery form fields for Wink photo (type=23).
func BuildPhotoDelivery(sourceURL string, ops []PhotoOp) ([]Pair, error) {
	if len(ops) == 0 {
		ops = []PhotoOp{{Kind: "quality", Level: 1}}
	}
	opList := make([]map[string]int, 0, len(ops))
	qParams := make(map[string]map[string]any, len(ops))

	for _, op := range ops {
		t, ok := WinkOpType[op.Kind]
		if !ok {
			return nil, fmt.Errorf("unsupported photo op %q (use: quality, super, denoise, color, night)", op.Kind)
		}
		opList = append(opList, map[string]int{"type": t, "level": op.Level})
		if key, ok := winkPhotoPolling[fmt.Sprintf("%s:%d", op.Kind, op.Level)]; ok {
			p := map[string]any{}
			switch op.Kind {
			case "quality":
				p["return_ext"] = 1
			case "super":
				p["sr_mode"] = op.Level
			case "denoise":
				levels := map[int]string{1: "low", 2: "median", 3: "high"}
				if v, ok := levels[op.Level]; ok {
					p["denoise_level"] = v
				}
			case "night":
				levels := map[int]string{1: "low", 2: "median"}
				if v, ok := levels[op.Level]; ok {
					p["denoise_level"] = v
				}
			}
			qParams[fmt.Sprintf("%d", key)] = p
		}
	}

	extJSON, _ := json.Marshal(map[string]any{"operationList": opList})
	qJSON, _ := json.Marshal(qParams)
	return []Pair{
		{"type", "23"},
		{"source_url", sourceURL},
		{"media_info", "{}"},
		{"quality_ai_params", string(qJSON)},
		{"ext_params", string(extJSON)},
		{"j420_trans", "0"},
	}, nil
}

// DeliverPhoto submits a Wink photo HD/AI repair job (type=23).
func (c *WinkClient) DeliverPhoto(sourceURL string, ops []PhotoOp) (int, []byte, error) {
	fields, err := BuildPhotoDelivery(sourceURL, ops)
	if err != nil {
		return 0, nil, err
	}
	return c.do(http.MethodPost, "/meitu_ai/delivery", fields)
}

// Query polls a Wink task by msg_id.
func (c *WinkClient) Query(msgID string) (int, []byte, error) {
	return c.do(http.MethodGet, "/meitu_ai/query", []Pair{
		{"msg_id", msgID},
		{"invoke_from", "1"},
	})
}
