package meitu

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"testing"
)

func TestPathOf(t *testing.T) {
	cases := []struct{ in, want string }{
		{"/meitu_ai/delivery", "meitu_ai/delivery"},
		{"/v1/matting/query.json", "matting/query.json"},
		{"upload/policy", "upload/policy"},
		{"/builtin_material/localize", "builtin_material/localize"},
	}
	for _, tc := range cases {
		if got := PathOf(tc.in); got != tc.want {
			t.Errorf("PathOf(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMD5NibbleSwapHex(t *testing.T) {
	input := []byte("hello")
	raw := md5.Sum(input)
	std := hex.EncodeToString(raw[:])
	swapped := MD5NibbleSwapHex(input)
	if len(swapped) != 32 {
		t.Fatalf("expected 32 hex chars, got %d", len(swapped))
	}
	// Swapping each pair of hex digits back must reproduce standard MD5 hex.
	b := []byte(swapped)
	for i := 0; i < len(b); i += 2 {
		b[i], b[i+1] = b[i+1], b[i]
	}
	if string(b) != std {
		t.Fatalf("round-trip mismatch: got %s, want %s", string(b), std)
	}
}

func TestSignDeterministic(t *testing.T) {
	s1 := Sign("builtin_material/localize", []string{"b", "a"}, WinkSignID, 1700000000000)
	s2 := Sign("builtin_material/localize", []string{"a", "b"}, WinkSignID, 1700000000000)
	if s1.Sig != s2.Sig {
		t.Fatalf("Sign must sort values deterministically: %s != %s", s1.Sig, s2.Sig)
	}
	if s1.SigVersion != "1.2" {
		t.Fatalf("expected sigVersion 1.2, got %s", s1.SigVersion)
	}
}

func TestSecretsPresent(t *testing.T) {
	for _, id := range []string{WinkSignID, ZawaSignID, UploadSignID} {
		if SecretFor(id) == "" {
			t.Errorf("missing secret for clientID %s", id)
		}
	}
}

func TestBuildPhotoDelivery(t *testing.T) {
	fields, err := BuildPhotoDelivery("https://oss-vesdk-wink-priv.meitudata.com/test.jpg", []PhotoOp{{Kind: "quality", Level: 1}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	m := map[string]string{}
	for _, f := range fields {
		m[f.Key] = f.Value
	}
	if m["type"] != "23" {
		t.Fatalf("expected photo type 23, got %q", m["type"])
	}
	var qParams map[string]map[string]any
	if err := json.Unmarshal([]byte(m["quality_ai_params"]), &qParams); err != nil {
		t.Fatalf("invalid quality_ai_params JSON: %v", err)
	}
	if _, ok := qParams["2"]; !ok {
		t.Fatalf("expected polling key '2' for photo quality:1, got %s", m["quality_ai_params"])
	}
}

func TestIsMeituURL(t *testing.T) {
	if !IsMeituURL("https://oss-vesdk-wink-priv.meitudata.com/a.jpg") {
		t.Error("expected true for meitudata.com")
	}
	if IsMeituURL("https://example.com/a.jpg") {
		t.Error("expected false for example.com")
	}
}
