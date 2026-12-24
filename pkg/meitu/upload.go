package meitu

import (
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

const (
	UploadSignID = "6184556760494309377"
	UploadModule = "vesdk"
	PhotoType    = "vesdk-wink-photo"
)

var strategyHosts = []string{
	"https://strategy.app.meitudata.com/",
	"https://strategy-secondary.app.meituyun.com/",
}

// UploadResult is returned after uploading media to Meitu's Qiniu/OSS storage.
type UploadResult struct {
	URL     string `json:"url"`
	Storage string `json:"storage"`
}

type uploadPolicy struct {
	Order []string `json:"order"`
	Qiniu *struct {
		Token string `json:"token"`
		Key   string `json:"key"`
		URL   string `json:"url"`
	} `json:"qiniu"`
	OSS *struct {
		URL         string `json:"url"`
		Key         string `json:"key"`
		Region      string `json:"region"`
		AccessURL   string `json:"access_url"`
		Credentials struct {
			AccessKey    string `json:"access_key"`
			SecretKey    string `json:"secret_key"`
			SessionToken string `json:"session_token"`
		} `json:"credentials"`
	} `json:"oss"`
}

// IsMeituURL checks whether a URL already points to Meitu storage.
func IsMeituURL(raw string) bool {
	return strings.Contains(raw, "meitudata.com") || strings.Contains(raw, "meituyun.com")
}

func guessSuffix(filename string) string {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(filename)), ".")
	if ext != "" {
		return ext
	}
	return "jpg"
}

func guessMIME(filename string) string {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".bmp":
		return "image/bmp"
	case ".avif":
		return "image/avif"
	default:
		return "image/jpeg"
	}
}

func encodePairs(pairs []Pair) string {
	v := url.Values{}
	for _, p := range pairs {
		v.Add(p.Key, p.Value)
	}
	return v.Encode()
}

// RequestPhotoPolicy fetches an upload policy for images (vesdk-wink-photo).
func RequestPhotoPolicy(client *http.Client, filename string) (*uploadPolicy, error) {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	params := []Pair{
		{"app", UploadModule},
		{"type", PhotoType},
		{"count", "1"},
		{"version", "1.2.0.9"},
		{"app_version", "3.22.5"},
		{"support_s3_upload", "true"},
		{"suffix", guessSuffix(filename)},
		{"platform", "android"},
	}
	signed := SignedParams("upload/policy", params, UploadSignID, "", 0)
	qs := encodePairs(signed)

	var lastErr error
	for _, host := range strategyHosts {
		req, err := http.NewRequest(http.MethodGet, host+"upload/policy?"+qs, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", "okhttp/4.12.0")
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		var policies []uploadPolicy
		if err := json.Unmarshal(body, &policies); err != nil || len(policies) == 0 {
			lastErr = fmt.Errorf("upload/policy invalid response from %s (HTTP %d): %s", host, resp.StatusCode, string(body))
			continue
		}
		return &policies[0], nil
	}
	return nil, lastErr
}

// UploadPhoto uploads image bytes to Meitu storage (Qiniu preferred, OSS SigV4 fallback).
func UploadPhoto(client *http.Client, data []byte, filename string) (*UploadResult, error) {
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	if filename == "" {
		filename = "photo.jpg"
	}
	policy, err := RequestPhotoPolicy(client, filename)
	if err != nil {
		return nil, err
	}
	order := policy.Order
	if len(order) == 0 {
		order = []string{"qiniu"}
	}

	hasQiniu := false
	for _, o := range order {
		if o == "qiniu" {
			hasQiniu = true
			break
		}
	}

	if hasQiniu && policy.Qiniu != nil {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		_ = w.WriteField("token", policy.Qiniu.Token)
		_ = w.WriteField("key", policy.Qiniu.Key)

		h := make(textproto.MIMEHeader)
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, filename))
		h.Set("Content-Type", guessMIME(filename))
		fw, err := w.CreatePart(h)
		if err != nil {
			return nil, fmt.Errorf("upload qiniu multipart create failed: %w", err)
		}
		if _, err := fw.Write(data); err != nil {
			return nil, fmt.Errorf("upload qiniu write failed: %w", err)
		}
		_ = w.Close()

		target := policy.Qiniu.URL
		if target == "" {
			target = "https://up-qagw.meitudata.com"
		}
		req, err := http.NewRequest(http.MethodPost, strings.TrimRight(target, "/")+"/", &buf)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", w.FormDataContentType())
		req.Header.Set("User-Agent", "okhttp/4.12.0")

		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("qiniu upload request failed: %w", err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		var out struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal(body, &out); err == nil && out.URL != "" {
			return &UploadResult{URL: out.URL, Storage: "qiniu"}, nil
		}
		return nil, fmt.Errorf("qiniu upload failed (HTTP %d): %s", resp.StatusCode, string(body))
	}

	if policy.OSS != nil && policy.OSS.Credentials.AccessKey != "" {
		oss := policy.OSS
		now := time.Now().UTC()
		date := now.Format("20060102T150405Z")
		dateShort := now.Format("20060102")
		host := strings.TrimPrefix(strings.TrimPrefix(oss.URL, "https://"), "http://")
		if host == "" {
			host = "upload.meitudata.com"
		}
		md5Sum := md5.Sum(data)
		contentMD5 := base64.StdEncoding.EncodeToString(md5Sum[:])
		shaSum := sha256.Sum256(data)
		payloadHash := hex.EncodeToString(shaSum[:])

		scope := fmt.Sprintf("%s/%s/oss/aliyun_v4_request", dateShort, oss.Region)
		canonicalHeaders := fmt.Sprintf("content-md5:%s\nhost:%s\nx-oss-date:%s\nx-oss-security-token:%s\n",
			contentMD5, host, date, oss.Credentials.SessionToken)
		signedHeaders := "content-md5;host;x-oss-date;x-oss-security-token"
		canonicalRequest := strings.Join([]string{"PUT", "/" + oss.Key, "", canonicalHeaders, signedHeaders, payloadHash}, "\n")
		canonHash := sha256.Sum256([]byte(canonicalRequest))
		stringToSign := strings.Join([]string{"OSS4-HMAC-SHA256", date, scope, hex.EncodeToString(canonHash[:])}, "\n")

		hmacSHA := func(key []byte, msg string) []byte {
			mac := hmac.New(sha256.New, key)
			mac.Write([]byte(msg))
			return mac.Sum(nil)
		}
		kDate := hmacSHA([]byte("aliyun_v4"+oss.Credentials.SecretKey), dateShort)
		kRegion := hmacSHA(kDate, oss.Region)
		kService := hmacSHA(kRegion, "oss")
		kSigning := hmacSHA(kService, "aliyun_v4_request")
		sig := hex.EncodeToString(hmacSHA(kSigning, stringToSign))
		auth := fmt.Sprintf("OSS4-HMAC-SHA256 Credential=%s/%s, Signature=%s", oss.Credentials.AccessKey, scope, sig)

		targetURL := fmt.Sprintf("https://%s/%s", host, oss.Key)
		req, err := http.NewRequest(http.MethodPut, targetURL, bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-MD5", contentMD5)
		req.Header.Set("x-oss-date", date)
		req.Header.Set("x-oss-security-token", oss.Credentials.SessionToken)
		req.Header.Set("x-oss-content-sha256", "UNSIGNED-PAYLOAD")
		req.Header.Set("Authorization", auth)

		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("oss upload request failed: %w", err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			resURL := oss.AccessURL
			if resURL == "" {
				resURL = targetURL
			}
			return &UploadResult{URL: resURL, Storage: "oss"}, nil
		}
		return nil, fmt.Errorf("oss upload failed (HTTP %d): %s", resp.StatusCode, string(body))
	}

	return nil, fmt.Errorf("no supported upload provider in policy order: %v", order)
}

// EnsureMeituURL downloads a third-party image URL and uploads it to Meitu storage.
// If rawURL is already on Meitu storage, it is returned as-is.
func EnsureMeituURL(client *http.Client, rawURL string) (string, error) {
	if IsMeituURL(rawURL) {
		return rawURL, nil
	}
	if client == nil {
		client = &http.Client{Timeout: 45 * time.Second}
	}
	resp, err := client.Get(rawURL)
	if err != nil {
		return "", fmt.Errorf("fetch source image %s failed: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("fetch source image %s returned HTTP %d", rawURL, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 25<<20)) // 25 MiB safety cap
	if err != nil {
		return "", fmt.Errorf("read source image %s failed: %w", rawURL, err)
	}
	filename := filepath.Base(rawURL)
	if idx := strings.IndexByte(filename, '?'); idx != -1 {
		filename = filename[:idx]
	}
	res, err := UploadPhoto(client, data, filename)
	if err != nil {
		return "", err
	}
	return res.URL, nil
}
