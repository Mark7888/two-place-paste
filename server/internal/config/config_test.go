package config

import (
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// minimalEnv is the smallest configuration that validates.
func minimalEnv() map[string]string {
	return map[string]string{
		"TPP_PUBLIC_BASE_URL": "https://tpp.example.com",
		"ADMIN_PASSWORD":      "hunter2",
	}
}

func lookupFrom(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

// writeDotenv writes lines to a temp .env and returns its path.
func writeDotenv(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write dotenv: %v", err)
	}
	return path
}

func TestLoadDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := Load(Options{DotenvPath: filepath.Join(t.TempDir(), "absent.env"), Lookup: lookupFrom(minimalEnv())})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.HTTPAddr != DefaultHTTPAddr {
		t.Errorf("HTTPAddr = %q, want %q", cfg.HTTPAddr, DefaultHTTPAddr)
	}
	if cfg.Redis.Addr != DefaultRedisAddr {
		t.Errorf("Redis.Addr = %q, want %q", cfg.Redis.Addr, DefaultRedisAddr)
	}
	if cfg.Blob.Backend != BlobBackendDisk {
		t.Errorf("Blob.Backend = %q, want %q", cfg.Blob.Backend, BlobBackendDisk)
	}
	if cfg.Blob.SweepInterval != DefaultSweepInterval {
		t.Errorf("Blob.SweepInterval = %s, want %s", cfg.Blob.SweepInterval, DefaultSweepInterval)
	}
	if cfg.Entry.InlineMaxBytes != DefaultInlineMax {
		t.Errorf("Entry.InlineMaxBytes = %d, want %d", cfg.Entry.InlineMaxBytes, DefaultInlineMax)
	}
	if cfg.Entry.MaxBytes != DefaultEntryMax {
		t.Errorf("Entry.MaxBytes = %d, want %d", cfg.Entry.MaxBytes, DefaultEntryMax)
	}
	if cfg.Blob.MaxTotalBytes != 0 || cfg.Blob.MaxGroupBytes != DefaultGroupMax || cfg.Blob.MinFreeBytes != 0 {
		t.Errorf("Blob limits = total %d, group %d, min free %d; want 0, %d, 0",
			cfg.Blob.MaxTotalBytes, cfg.Blob.MaxGroupBytes, cfg.Blob.MinFreeBytes, DefaultGroupMax)
	}
	if cfg.SourceURL != DefaultSourceURL {
		t.Errorf("SourceURL = %q, want %q", cfg.SourceURL, DefaultSourceURL)
	}
	wantStore := StoreConfig{MaxGroupBytes: DefaultStoreGroupMax, MaxItemBytes: DefaultEntryMax, MaxGroupItems: DefaultStoreGroupItems}
	if cfg.Store != wantStore {
		t.Errorf("Store = %+v, want %+v", cfg.Store, wantStore)
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Errorf("LogLevel = %s, want info", cfg.LogLevel)
	}
	wantAPI := APIRates{ReadPerSecond: 10, ReadBurst: 60, WritePerSecond: 2, WriteBurst: 10}
	if cfg.Admin.API != wantAPI {
		t.Errorf("Admin.API = %+v, want %+v", cfg.Admin.API, wantAPI)
	}
	if cfg.Admin.UsesHash() {
		t.Error("Admin.UsesHash() = true, want false for a plaintext password")
	}
}

// A missing .env is a supported deployment: docker-compose injects env vars
// directly (ROADMAP P3e).
func TestLoadMissingDotenvIsNotAnError(t *testing.T) {
	t.Parallel()

	if _, err := Load(Options{
		DotenvPath: filepath.Join(t.TempDir(), "nope.env"),
		Lookup:     lookupFrom(minimalEnv()),
	}); err != nil {
		t.Fatalf("Load() error = %v, want nil", err)
	}
}

func TestLoadProcessEnvOverridesDotenv(t *testing.T) {
	t.Parallel()

	path := writeDotenv(t, strings.Join([]string{
		"TPP_PUBLIC_BASE_URL=https://from-file.example.com",
		"ADMIN_PASSWORD=from-file",
		"TPP_REDIS_ADDR=file-redis:6379",
	}, "\n"))

	cfg, err := Load(Options{
		DotenvPath: path,
		Lookup:     lookupFrom(map[string]string{"ADMIN_PASSWORD": "from-env"}),
	})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.Admin.Password != "from-env" {
		t.Errorf("Admin.Password = %q, want the process-environment value", cfg.Admin.Password)
	}
	if cfg.Redis.Addr != "file-redis:6379" {
		t.Errorf("Redis.Addr = %q, want the .env value", cfg.Redis.Addr)
	}
	if cfg.PublicBaseURL != "https://from-file.example.com" {
		t.Errorf("PublicBaseURL = %q, want the .env value", cfg.PublicBaseURL)
	}
}

// SPEC §4.4 / §9: switching to a hashed admin password must be config-only.
func TestLoadAdminCredentialModes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		env      map[string]string
		wantErr  string
		wantHash bool
	}{
		{
			name:     "plaintext password",
			env:      map[string]string{"TPP_PUBLIC_BASE_URL": "https://x.example", "ADMIN_PASSWORD": "pw"},
			wantHash: false,
		},
		{
			name:     "hashed password",
			env:      map[string]string{"TPP_PUBLIC_BASE_URL": "https://x.example", "ADMIN_PASSWORD_HASH": "$2y$10$abc"},
			wantHash: true,
		},
		{
			name:    "neither set",
			env:     map[string]string{"TPP_PUBLIC_BASE_URL": "https://x.example"},
			wantErr: "neither is set",
		},
		{
			name: "both set",
			env: map[string]string{
				"TPP_PUBLIC_BASE_URL": "https://x.example",
				"ADMIN_PASSWORD":      "pw",
				"ADMIN_PASSWORD_HASH": "$2y$10$abc",
			},
			wantErr: "both are set",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg, err := Load(Options{DotenvPath: filepath.Join(t.TempDir(), "absent.env"), Lookup: lookupFrom(tt.env)})
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("Load() error = nil, want error containing %q", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Load() error = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if got := cfg.Admin.UsesHash(); got != tt.wantHash {
				t.Errorf("Admin.UsesHash() = %v, want %v", got, tt.wantHash)
			}
		})
	}
}

func TestLoadValidationErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{
			name:    "missing public base url",
			env:     map[string]string{"ADMIN_PASSWORD": "pw"},
			wantErr: "TPP_PUBLIC_BASE_URL is required",
		},
		{
			name:    "public base url without scheme",
			env:     map[string]string{"ADMIN_PASSWORD": "pw", "TPP_PUBLIC_BASE_URL": "tpp.example.com"},
			wantErr: "must start with http:// or https://",
		},
		{
			name:    "source url without scheme",
			env:     map[string]string{"ADMIN_PASSWORD": "pw", "TPP_PUBLIC_BASE_URL": "https://x.example", "TPP_SOURCE_URL": "github.com/someone/fork"},
			wantErr: "TPP_SOURCE_URL must start with http:// or https://",
		},
		{
			name:    "operator url without scheme",
			env:     map[string]string{"ADMIN_PASSWORD": "pw", "TPP_PUBLIC_BASE_URL": "https://x.example", "TPP_RELAY_OPERATOR_URL": "tpp.example.com/help"},
			wantErr: "TPP_RELAY_OPERATOR_URL must be an absolute http:// or https:// URL with a host",
		},
		{
			name:    "unknown blob backend",
			env:     map[string]string{"ADMIN_PASSWORD": "pw", "TPP_PUBLIC_BASE_URL": "https://x.example", "TPP_BLOB_BACKEND": "gcs"},
			wantErr: `got "gcs"`,
		},
		{
			name:    "inline max above hard cap",
			env:     map[string]string{"ADMIN_PASSWORD": "pw", "TPP_PUBLIC_BASE_URL": "https://x.example", "TPP_ENTRY_INLINE_MAX_BYTES": "99999999999"},
			wantErr: "must not exceed TPP_ENTRY_MAX_BYTES",
		},
		{
			name:    "non-numeric integer",
			env:     map[string]string{"ADMIN_PASSWORD": "pw", "TPP_PUBLIC_BASE_URL": "https://x.example", "TPP_REDIS_DB": "two"},
			wantErr: `TPP_REDIS_DB: "two" is not an integer`,
		},
		{
			name:    "bad duration",
			env:     map[string]string{"ADMIN_PASSWORD": "pw", "TPP_PUBLIC_BASE_URL": "https://x.example", "TPP_BLOB_SWEEP_INTERVAL": "ten minutes"},
			wantErr: "is not a duration",
		},
		{
			name:    "zero API rate",
			env:     map[string]string{"ADMIN_PASSWORD": "pw", "TPP_PUBLIC_BASE_URL": "https://x.example", "TPP_API_WRITE_RATE": "0"},
			wantErr: "TPP_API_WRITE_RATE must be a positive whole number, got 0",
		},
		{
			name:    "bad log level",
			env:     map[string]string{"ADMIN_PASSWORD": "pw", "TPP_PUBLIC_BASE_URL": "https://x.example", "TPP_LOG_LEVEL": "chatty"},
			wantErr: "is not a log level",
		},
		{
			name:    "bad byte size",
			env:     map[string]string{"ADMIN_PASSWORD": "pw", "TPP_PUBLIC_BASE_URL": "https://x.example", "TPP_BLOB_MAX_TOTAL_BYTES": "5 gallons"},
			wantErr: `TPP_BLOB_MAX_TOTAL_BYTES: "5 gallons" is not a size`,
		},
		{
			name:    "negative limit",
			env:     map[string]string{"ADMIN_PASSWORD": "pw", "TPP_PUBLIC_BASE_URL": "https://x.example", "TPP_BLOB_MIN_FREE_BYTES": "-1"},
			wantErr: "TPP_BLOB_MIN_FREE_BYTES must not be negative",
		},
		{
			name:    "total limit below one entry",
			env:     map[string]string{"ADMIN_PASSWORD": "pw", "TPP_PUBLIC_BASE_URL": "https://x.example", "TPP_BLOB_MAX_TOTAL_BYTES": "1MiB"},
			wantErr: "TPP_BLOB_MAX_TOTAL_BYTES (1048576) must be 0 (unlimited) or at least TPP_ENTRY_MAX_BYTES",
		},
		{
			name:    "group limit below one entry",
			env:     map[string]string{"ADMIN_PASSWORD": "pw", "TPP_PUBLIC_BASE_URL": "https://x.example", "TPP_BLOB_MAX_GROUP_BYTES": "5MB"},
			wantErr: "TPP_BLOB_MAX_GROUP_BYTES (5000000) must be 0 (unlimited) or at least TPP_ENTRY_MAX_BYTES",
		},
		{
			name:    "negative sweep interval",
			env:     map[string]string{"ADMIN_PASSWORD": "pw", "TPP_PUBLIC_BASE_URL": "https://x.example", "TPP_BLOB_SWEEP_INTERVAL": "-5m"},
			wantErr: "TPP_BLOB_SWEEP_INTERVAL must be positive",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := Load(Options{DotenvPath: filepath.Join(t.TempDir(), "absent.env"), Lookup: lookupFrom(tt.env)})
			if err == nil {
				t.Fatalf("Load() error = nil, want error containing %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Load() error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

// Every problem should surface in one pass so an operator edits .env once.
func TestLoadReportsAllErrorsAtOnce(t *testing.T) {
	t.Parallel()

	_, err := Load(Options{
		DotenvPath: filepath.Join(t.TempDir(), "absent.env"),
		Lookup:     lookupFrom(map[string]string{"TPP_BLOB_BACKEND": "gcs"}),
	})
	if err == nil {
		t.Fatal("Load() error = nil, want a combined error")
	}
	for _, want := range []string{"TPP_PUBLIC_BASE_URL is required", "neither is set", "TPP_BLOB_BACKEND"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Load() error = %v, want it to contain %q", err, want)
		}
	}
}

func TestLoadTrimsTrailingSlashFromBaseURL(t *testing.T) {
	t.Parallel()

	cfg, err := Load(Options{
		DotenvPath: filepath.Join(t.TempDir(), "absent.env"),
		Lookup:     lookupFrom(map[string]string{"ADMIN_PASSWORD": "pw", "TPP_PUBLIC_BASE_URL": "https://x.example/"}),
	})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.PublicBaseURL != "https://x.example" {
		t.Errorf("PublicBaseURL = %q, want the trailing slash trimmed", cfg.PublicBaseURL)
	}
}

// SPEC §4.5 depends on entry lifetimes being immutable; assert nobody has
// quietly made them configurable.
func TestSpecConstants(t *testing.T) {
	t.Parallel()

	if EntryTTL != 24*time.Hour {
		t.Errorf("EntryTTL = %s, want 24h (SPEC §4.2; the §4.5 GC scheme depends on it)", EntryTTL)
	}
	if PairingTokenTTL != 5*time.Minute {
		t.Errorf("PairingTokenTTL = %s, want 5m (SPEC §3.2)", PairingTokenTTL)
	}
}

func TestLoadChunkSettings(t *testing.T) {
	t.Parallel()

	cfg, err := Load(Options{DotenvPath: filepath.Join(t.TempDir(), "absent.env"), Lookup: lookupFrom(minimalEnv())})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Entry.MaxBytes != 50<<20 || cfg.Entry.ChunkBytes != 8<<20 || cfg.Entry.UploadTTL != 10*time.Minute {
		t.Errorf("Entry = %+v, want 50 MiB cap, 8 MiB chunks, 10m upload TTL", cfg.Entry)
	}

	for _, tt := range []struct {
		set     map[string]string
		wantErr string
	}{
		{map[string]string{"TPP_ENTRY_CHUNK_BYTES": "11MiB"}, "TPP_ENTRY_CHUNK_BYTES must be between"},
		{map[string]string{"TPP_ENTRY_CHUNK_BYTES": "1KiB"}, "TPP_ENTRY_CHUNK_BYTES must be between"},
		{map[string]string{"TPP_BLOB_BACKEND": "s3", "TPP_S3_BUCKET": "b", "TPP_ENTRY_CHUNK_BYTES": "4MiB"}, "between 5242880 and 10485760 bytes for the s3 backend"},
		{map[string]string{"TPP_UPLOAD_SESSION_TTL": "3h"}, "TPP_UPLOAD_SESSION_TTL must be between 1m and 1h"},
		{map[string]string{"TPP_ENTRY_INLINE_MAX_BYTES": "11MiB"}, "must not exceed the single-frame cap"},
	} {
		env := minimalEnv()
		for k, v := range tt.set {
			env[k] = v
		}
		_, err := Load(Options{DotenvPath: filepath.Join(t.TempDir(), "absent.env"), Lookup: lookupFrom(env)})
		if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
			t.Errorf("Load(%v) error = %v, want it to contain %q", tt.set, err, tt.wantErr)
		}
	}
}

func TestLoadByteSizes(t *testing.T) {
	t.Parallel()

	env := minimalEnv()
	env["TPP_BLOB_MAX_TOTAL_BYTES"] = "5GiB"
	env["TPP_BLOB_MAX_GROUP_BYTES"] = "0"
	env["TPP_ENTRY_MAX_BYTES"] = "10485760"
	env["TPP_ENTRY_INLINE_MAX_BYTES"] = "256 KiB"
	cfg, err := Load(Options{DotenvPath: filepath.Join(t.TempDir(), "absent.env"), Lookup: lookupFrom(env)})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Blob.MaxTotalBytes != 5<<30 || cfg.Blob.MaxGroupBytes != 0 {
		t.Errorf("Blob limits = %d / %d, want %d / 0", cfg.Blob.MaxTotalBytes, cfg.Blob.MaxGroupBytes, int64(5<<30))
	}
	if cfg.Entry.MaxBytes != 10<<20 || cfg.Entry.InlineMaxBytes != 256<<10 {
		t.Errorf("Entry limits = %d / %d, want %d / %d", cfg.Entry.MaxBytes, cfg.Entry.InlineMaxBytes, 10<<20, 256<<10)
	}
}

func TestParseByteSize(t *testing.T) {
	t.Parallel()

	good := map[string]int64{
		"0":        0,
		"1048576":  1 << 20,
		"512B":     512,
		"500MB":    500e6,
		"500mb":    500e6,
		"5GiB":     5 << 30,
		"5 GiB":    5 << 30,
		"1.5GiB":   3 << 29,
		"64k":      64 << 10,
		"2T":       2 << 40,
		" 10MiB  ": 10 << 20,
	}
	for in, want := range good {
		got, err := ParseByteSize(in)
		if err != nil || got != want {
			t.Errorf("ParseByteSize(%q) = %d, %v; want %d, nil", in, got, err, want)
		}
	}
	for _, in := range []string{"", "GiB", "5 gallons", "1..5MB", "9999999999999TiB", "1e3"} {
		if got, err := ParseByteSize(in); err == nil {
			t.Errorf("ParseByteSize(%q) = %d, nil; want an error", in, got)
		}
	}
}

func TestLoadS3(t *testing.T) {
	t.Parallel()

	secretFile := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secretFile, []byte("from-a-file\n"), 0o600); err != nil {
		t.Fatalf("write secret: %v", err)
	}
	env := minimalEnv()
	env["TPP_BLOB_BACKEND"] = "s3"
	env["TPP_S3_ENDPOINT"] = "http://minio:9000/"
	env["TPP_S3_BUCKET"] = "tpp"
	env["TPP_S3_ACCESS_KEY_ID"] = "tpp-relay"
	env["TPP_S3_SECRET_ACCESS_KEY_FILE"] = secretFile
	env["TPP_S3_CREATE_BUCKET"] = "yes"

	cfg, err := Load(Options{DotenvPath: filepath.Join(t.TempDir(), "absent.env"), Lookup: lookupFrom(env)})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := S3Config{
		Endpoint: "minio:9000", UseSSL: false, Region: "us-east-1", Bucket: "tpp",
		AccessKeyID: "tpp-relay", SecretAccessKey: "from-a-file", PathStyle: "auto", CreateBucket: true,
	}
	if cfg.Blob.S3 != want {
		t.Errorf("Blob.S3 = %+v, want %+v", cfg.Blob.S3, want)
	}

	// An endpoint without a scheme is https unless told otherwise, and an
	// explicit TPP_S3_USE_SSL wins over the scheme.
	env["TPP_S3_ENDPOINT"] = "s3.example.com"
	cfg, err = Load(Options{DotenvPath: filepath.Join(t.TempDir(), "absent.env"), Lookup: lookupFrom(env)})
	if err != nil || !cfg.Blob.S3.UseSSL {
		t.Errorf("bare endpoint: UseSSL = %v, %v; want true", cfg.Blob.S3.UseSSL, err)
	}
	env["TPP_S3_ENDPOINT"] = "http://minio:9000"
	env["TPP_S3_USE_SSL"] = "true"
	cfg, err = Load(Options{DotenvPath: filepath.Join(t.TempDir(), "absent.env"), Lookup: lookupFrom(env)})
	if err != nil || !cfg.Blob.S3.UseSSL {
		t.Errorf("explicit TPP_S3_USE_SSL: UseSSL = %v, %v; want true", cfg.Blob.S3.UseSSL, err)
	}
}

func TestLoadS3Errors(t *testing.T) {
	t.Parallel()

	base := func() map[string]string {
		env := minimalEnv()
		env["TPP_BLOB_BACKEND"] = "s3"
		env["TPP_S3_BUCKET"] = "tpp"
		return env
	}
	tests := []struct {
		name    string
		set     map[string]string
		wantErr string
	}{
		{"no bucket", map[string]string{"TPP_S3_BUCKET": ""}, "TPP_S3_BUCKET is required"},
		{"half the credentials", map[string]string{"TPP_S3_ACCESS_KEY_ID": "id"}, "set both TPP_S3_ACCESS_KEY_ID and TPP_S3_SECRET_ACCESS_KEY"},
		{"endpoint with a path", map[string]string{"TPP_S3_ENDPOINT": "https://s3.example.com/tpp"}, "TPP_S3_ENDPOINT must be host[:port]"},
		{"bad path style", map[string]string{"TPP_S3_PATH_STYLE": "sideways"}, "TPP_S3_PATH_STYLE must be auto, path or virtual"},
		{"bad boolean", map[string]string{"TPP_S3_CREATE_BUCKET": "perhaps"}, `TPP_S3_CREATE_BUCKET: "perhaps" is not a boolean`},
		{"secret and file", map[string]string{"TPP_S3_ACCESS_KEY_ID": "id", "TPP_S3_SECRET_ACCESS_KEY": "s", "TPP_S3_SECRET_ACCESS_KEY_FILE": "/x"}, "not both"},
		{"missing secret file", map[string]string{"TPP_S3_ACCESS_KEY_ID": "id", "TPP_S3_SECRET_ACCESS_KEY_FILE": "/no/such/file"}, "TPP_S3_SECRET_ACCESS_KEY_FILE"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := base()
			for k, v := range tt.set {
				env[k] = v
			}
			_, err := Load(Options{DotenvPath: filepath.Join(t.TempDir(), "absent.env"), Lookup: lookupFrom(env)})
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Load() error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

// TestLoadStore: the store limits are read as byte sizes, the item cap
// follows the entry cap unless set — cut down to what the store limits hold —
// and nonsense is refused.
func TestLoadStore(t *testing.T) {
	t.Parallel()

	env := minimalEnv()
	env["TPP_STORE_MAX_TOTAL_BYTES"] = "2GiB"
	env["TPP_STORE_MAX_GROUP_BYTES"] = "10MiB"
	env["TPP_STORE_MAX_GROUP_ITEMS"] = "50"
	env["TPP_ENTRY_MAX_BYTES"] = "20MiB"
	cfg, err := Load(Options{DotenvPath: filepath.Join(t.TempDir(), "absent.env"), Lookup: lookupFrom(env)})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	// The 20 MiB entry cap does not fit a 10 MiB store, so the item cap is
	// what one item may take there besides its record.
	want := StoreConfig{MaxTotalBytes: 2 << 30, MaxGroupBytes: 10 << 20, MaxItemBytes: 10<<20 - StoreItemRecordBytes, MaxGroupItems: 50}
	if cfg.Store != want {
		t.Errorf("Store = %+v, want %+v", cfg.Store, want)
	}
	if got := cfg.Store.MinLimitBytes(); got != 10<<20 {
		t.Errorf("MinLimitBytes() = %d, want %d", got, 10<<20)
	}

	tests := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{"negative group limit", map[string]string{"TPP_STORE_MAX_GROUP_BYTES": "-1"}, "TPP_STORE_MAX_GROUP_BYTES must not be negative"},
		{"no items", map[string]string{"TPP_STORE_MAX_GROUP_ITEMS": "0"}, "TPP_STORE_MAX_GROUP_ITEMS must be at least 1"},
		{"negative item cap", map[string]string{"TPP_STORE_MAX_ITEM_BYTES": "-5"}, "TPP_STORE_MAX_ITEM_BYTES must be positive"},
		{
			"group limit below one item",
			map[string]string{"TPP_STORE_MAX_ITEM_BYTES": "20MiB", "TPP_STORE_MAX_GROUP_BYTES": "10MiB"},
			"TPP_STORE_MAX_GROUP_BYTES (10485760) must be 0 (unlimited) or at least TPP_STORE_MAX_ITEM_BYTES plus one item's record",
		},
		{
			"total limit below one item",
			map[string]string{"TPP_STORE_MAX_ITEM_BYTES": "20MiB", "TPP_STORE_MAX_TOTAL_BYTES": "20MiB"},
			"TPP_STORE_MAX_TOTAL_BYTES (20971520) must be 0 (unlimited) or at least TPP_STORE_MAX_ITEM_BYTES plus one item's record",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := minimalEnv()
			maps.Copy(env, tt.env)
			_, err := Load(Options{DotenvPath: filepath.Join(t.TempDir(), "absent.env"), Lookup: lookupFrom(env)})
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Load() error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

// TestDefaultStoreItemBytes: the default item cap is the entry cap, cut to
// fit one item and its record within each store limit that is set.
func TestDefaultStoreItemBytes(t *testing.T) {
	t.Parallel()

	const entryMax = 50 << 20
	tests := []struct {
		name   string
		limits []int64
		want   int64
	}{
		{"no limits", []int64{0, 0}, entryMax},
		{"limits above the entry cap", []int64{100 << 20, 1 << 30}, entryMax},
		{"group limit exactly one entry and record", []int64{entryMax + StoreItemRecordBytes, 0}, entryMax},
		{"group limit below", []int64{10 << 20, 0}, 10<<20 - StoreItemRecordBytes},
		{"total limit below", []int64{0, 20 << 20}, 20<<20 - StoreItemRecordBytes},
		{"smallest wins", []int64{30 << 20, 20 << 20}, 20<<20 - StoreItemRecordBytes},
		{"limit too small for any item is left to Validate", []int64{100, 0}, entryMax},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := defaultStoreItemBytes(entryMax, tt.limits...); got != tt.want {
				t.Errorf("defaultStoreItemBytes() = %d, want %d", got, tt.want)
			}
		})
	}
}

// TestLoadOperatorURL: the operator's website is optional, trimmed, and
// otherwise kept exactly as written.
func TestLoadOperatorURL(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, value, want string }{
		{"unset", "", ""},
		{"kept as written", "https://tpp.example.com/something?lang=en", "https://tpp.example.com/something?lang=en"},
		{"trimmed", "  https://example.com/help  ", "https://example.com/help"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := minimalEnv()
			if tt.value != "" {
				env["TPP_RELAY_OPERATOR_URL"] = tt.value
			}
			cfg, err := Load(Options{DotenvPath: filepath.Join(t.TempDir(), "absent.env"), Lookup: lookupFrom(env)})
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if cfg.OperatorURL != tt.want {
				t.Errorf("OperatorURL = %q, want %q", cfg.OperatorURL, tt.want)
			}
		})
	}
}

func TestValidOperatorURL(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		url  string
		want bool
	}{
		{"https://tpp.example.com/something", true},
		{"http://192.168.1.10:8080/", true},
		{"https://example.com/help?lang=en#contact", true},
		{"tpp.example.com/something", false},
		{"ftp://example.com/", false},
		{"javascript:alert(1)", false},
		{"https://", false},
		{"https:example.com", false},
		{"https://user:pw@example.com/", false},
		{"https://example.com/a b", false},
		{"", false},
	} {
		t.Run(tt.url, func(t *testing.T) {
			t.Parallel()
			if got := ValidOperatorURL(tt.url); got != tt.want {
				t.Errorf("ValidOperatorURL(%q) = %v, want %v", tt.url, got, tt.want)
			}
		})
	}
}

func TestLoadMetrics(t *testing.T) {
	t.Parallel()

	tokenFile := filepath.Join(t.TempDir(), "metrics-token")
	if err := os.WriteFile(tokenFile, []byte("from-file\n"), 0o600); err != nil {
		t.Fatalf("write token file: %v", err)
	}

	tests := []struct {
		name     string
		env      map[string]string
		want     MetricsConfig
		wantAddr string
	}{
		{
			name:     "off by default",
			want:     MetricsConfig{Host: DefaultMetricsHost, Port: DefaultMetricsPort},
			wantAddr: "127.0.0.1:9090",
		},
		{
			name: "enabled with every setting",
			env: map[string]string{
				"TPP_METRICS_ENABLED": "true",
				"TPP_METRICS_HOST":    "0.0.0.0",
				"TPP_METRICS_PORT":    "9100",
				"TPP_METRICS_TOKEN":   "s3cret",
			},
			want:     MetricsConfig{Enabled: true, Host: "0.0.0.0", Port: 9100, Token: "s3cret"},
			wantAddr: "0.0.0.0:9100",
		},
		{
			name:     "token from a file",
			env:      map[string]string{"TPP_METRICS_ENABLED": "yes", "TPP_METRICS_TOKEN_FILE": tokenFile},
			want:     MetricsConfig{Enabled: true, Host: DefaultMetricsHost, Port: DefaultMetricsPort, Token: "from-file"},
			wantAddr: "127.0.0.1:9090",
		},
		{
			name:     "IPv6 host is bracketed",
			env:      map[string]string{"TPP_METRICS_ENABLED": "1", "TPP_METRICS_HOST": "::1"},
			want:     MetricsConfig{Enabled: true, Host: "::1", Port: DefaultMetricsPort},
			wantAddr: "[::1]:9090",
		},
		{
			name:     "disabled ignores a bad port",
			env:      map[string]string{"TPP_METRICS_PORT": "0"},
			want:     MetricsConfig{Host: DefaultMetricsHost, Port: 0},
			wantAddr: "127.0.0.1:0",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := minimalEnv()
			maps.Copy(env, tt.env)
			cfg, err := Load(Options{DotenvPath: filepath.Join(t.TempDir(), "absent.env"), Lookup: lookupFrom(env)})
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if cfg.Metrics != tt.want {
				t.Errorf("Metrics = %+v, want %+v", cfg.Metrics, tt.want)
			}
			if got := cfg.Metrics.Addr(); got != tt.wantAddr {
				t.Errorf("Metrics.Addr() = %q, want %q", got, tt.wantAddr)
			}
		})
	}
}

func TestLoadMetricsErrors(t *testing.T) {
	t.Parallel()

	tokenFile := filepath.Join(t.TempDir(), "metrics-token")
	if err := os.WriteFile(tokenFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("write token file: %v", err)
	}

	tests := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{
			name:    "port zero",
			env:     map[string]string{"TPP_METRICS_ENABLED": "true", "TPP_METRICS_PORT": "0"},
			wantErr: "TPP_METRICS_PORT must be between 1 and 65535, got 0",
		},
		{
			name:    "port too high",
			env:     map[string]string{"TPP_METRICS_ENABLED": "true", "TPP_METRICS_PORT": "70000"},
			wantErr: "TPP_METRICS_PORT must be between 1 and 65535, got 70000",
		},
		{
			name:    "port not a number",
			env:     map[string]string{"TPP_METRICS_ENABLED": "true", "TPP_METRICS_PORT": "http"},
			wantErr: `TPP_METRICS_PORT: "http" is not an integer`,
		},
		{
			name:    "same port as the relay",
			env:     map[string]string{"TPP_METRICS_ENABLED": "true", "TPP_METRICS_PORT": "8080"},
			wantErr: `TPP_METRICS_PORT (8080) must differ from the port of TPP_HTTP_ADDR (":8080")`,
		},
		{
			name:    "same port as a relay on a host",
			env:     map[string]string{"TPP_METRICS_ENABLED": "true", "TPP_HTTP_ADDR": "127.0.0.1:9090"},
			wantErr: "must differ from the port of TPP_HTTP_ADDR",
		},
		{
			name:    "blank host",
			env:     map[string]string{"TPP_METRICS_ENABLED": "true", "TPP_METRICS_HOST": " "},
			wantErr: "TPP_METRICS_HOST must not be empty",
		},
		{
			name:    "not a boolean",
			env:     map[string]string{"TPP_METRICS_ENABLED": "maybe"},
			wantErr: `TPP_METRICS_ENABLED: "maybe" is not a boolean`,
		},
		{
			name:    "token and token file",
			env:     map[string]string{"TPP_METRICS_TOKEN": "a", "TPP_METRICS_TOKEN_FILE": tokenFile},
			wantErr: "set TPP_METRICS_TOKEN or TPP_METRICS_TOKEN_FILE, not both",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := minimalEnv()
			maps.Copy(env, tt.env)
			_, err := Load(Options{DotenvPath: filepath.Join(t.TempDir(), "absent.env"), Lookup: lookupFrom(env)})
			if err == nil {
				t.Fatalf("Load() error = nil, want one containing %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Load() error = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}
}
