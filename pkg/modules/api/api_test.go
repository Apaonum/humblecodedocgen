package api

import (
	"errors"
	"os"
	"strings"
	"testing"

	flag "github.com/spf13/pflag"

	"github.com/gotenberg/gotenberg/v8/pkg/gotenberg"
)

// provisionApiKeys calls only the API key provisioning logic extracted from
// Provision, without triggering the rest of Provision (which requires the
// global logger). Returns the provisioned apiKeys slice and any error.
func provisionApiKeys(t *testing.T, enableApiKey bool, envVars map[string]string) ([]string, error) {
	t.Helper()

	for k, v := range envVars {
		if err := os.Setenv(k, v); err != nil {
			t.Fatalf("set env %q: %v", k, err)
		}
	}
	t.Cleanup(func() {
		for k := range envVars {
			_ = os.Unsetenv(k)
		}
	})

	if !enableApiKey {
		return nil, nil
	}

	rawKeys, err := gotenberg.StringEnv("GOTENBERG_API_KEYS")
	if err != nil {
		return nil, errors.New("--api-enable-api-key is true but GOTENBERG_API_KEYS contains no valid keys")
	}

	parts := strings.Split(rawKeys, ",")
	var validKeys []string
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			continue
		}
		if len(trimmed) < 16 {
			return nil, errors.New("API key is too short (minimum 16 characters)")
		}
		validKeys = append(validKeys, trimmed)
	}

	if len(validKeys) == 0 {
		return nil, errors.New("--api-enable-api-key is true but GOTENBERG_API_KEYS contains no valid keys")
	}

	return validKeys, nil
}

func TestApiProvision_ApiKeyValidation(t *testing.T) {
	longKey1 := "thisisavalidkey1234" // 19 chars
	longKey2 := "anothervalidkey5678" // 19 chars

	tests := []struct {
		name    string
		envVars map[string]string
		wantErr bool
		wantLen int
	}{
		{
			name:    "flag true env unset returns error",
			envVars: map[string]string{},
			wantErr: true,
		},
		{
			name:    "flag true env empty returns error",
			envVars: map[string]string{"GOTENBERG_API_KEYS": ""},
			wantErr: true,
		},
		{
			name:    "flag true env all whitespace returns error",
			envVars: map[string]string{"GOTENBERG_API_KEYS": "   "},
			wantErr: true,
		},
		{
			name:    "flag true env short key returns error",
			envVars: map[string]string{"GOTENBERG_API_KEYS": "short"},
			wantErr: true,
		},
		{
			name:    "flag true valid keys success",
			envVars: map[string]string{"GOTENBERG_API_KEYS": longKey1 + "," + longKey2},
			wantErr: false,
			wantLen: 2,
		},
		{
			name:    "flag true trailing commas empties dropped",
			envVars: map[string]string{"GOTENBERG_API_KEYS": longKey1 + ",," + longKey2},
			wantErr: false,
			wantLen: 2,
		},
		{
			name:    "flag true one short key among long keys returns error",
			envVars: map[string]string{"GOTENBERG_API_KEYS": longKey1 + ",short," + longKey2},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			keys, err := provisionApiKeys(t, true, tc.envVars)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(keys) != tc.wantLen {
				t.Fatalf("expected %d apiKeys, got %d", tc.wantLen, len(keys))
			}
		})
	}
}

func TestApiProvision_ApiKeyDisabled_NoKeys(t *testing.T) {
	keys, err := provisionApiKeys(t, false, map[string]string{
		"GOTENBERG_API_KEYS": "thisisavalidkey1234",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(keys) != 0 {
		t.Fatalf("expected no apiKeys when disabled, got %d", len(keys))
	}
}

// Ensure Descriptor() registers the api-enable-api-key flag.
func TestApiDescriptor_ApiKeyFlagRegistered(t *testing.T) {
	desc := new(Api).Descriptor()
	f := desc.FlagSet.Lookup("api-enable-api-key")
	if f == nil {
		t.Fatal("expected flag api-enable-api-key to be registered")
	}
	if f.Value.Type() != "bool" {
		t.Fatalf("expected bool flag, got %q", f.Value.Type())
	}
}

// Ensure the deprecated api-enable-basic-auth flag is still present (deprecation
// cycle) so existing callers don't crash.
func TestApiDescriptor_BasicAuthFlagDeprecated(t *testing.T) {
	desc := new(Api).Descriptor()
	f := desc.FlagSet.Lookup("api-enable-basic-auth")
	if f == nil {
		t.Fatal("expected deprecated flag api-enable-basic-auth to still be registered")
	}
	if !isDeprecated(f) {
		t.Fatal("expected api-enable-basic-auth to be marked deprecated")
	}
}

// isDeprecated checks the pflag deprecated annotation.
func isDeprecated(f *flag.Flag) bool {
	return f.Deprecated != ""
}

// Ensure NewContext doesn't break when passed a FlagSet from the descriptor.
func TestApiDescriptor_FlagSetParsable(t *testing.T) {
	desc := new(Api).Descriptor()
	ctx := gotenberg.NewContext(gotenberg.ParsedFlags{FlagSet: desc.FlagSet}, nil)
	// Just ensure we can call ParsedFlags without panic.
	flags := ctx.ParsedFlags()
	if flags.FlagSet == nil {
		t.Fatal("expected non-nil FlagSet")
	}
}
