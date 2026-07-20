package modelrouter

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"deepseek-orca/internal/config"
	"deepseek-orca/internal/provider/openai"
)

// FreePool manages discovered free models from user-configured endpoints.
type FreePool struct {
	mu    sync.RWMutex
	path  string
	file  FreePoolFile
}

func FreePoolPath() string {
	base := config.MemoryUserDir()
	if base == "" {
		return ""
	}
	return filepath.Join(base, "free-models.json")
}

func NewFreePool(path string) *FreePool {
	if path == "" {
		path = FreePoolPath()
	}
	p := &FreePool{path: path}
	_ = p.Load()
	return p
}

func (p *FreePool) Load() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.path == "" {
		return nil
	}
	raw, err := os.ReadFile(p.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var f FreePoolFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return err
	}
	p.file = f
	return nil
}

func (p *FreePool) Save() error {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.path == "" {
		return fmt.Errorf("free pool: no path")
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(p.file, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p.path, raw, 0o644)
}

func (p *FreePool) Models() []FreeModel {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]FreeModel, len(p.file.Models))
	copy(out, p.file.Models)
	return out
}

func (p *FreePool) Refs() []string {
	models := p.Models()
	out := make([]string, 0, len(models))
	for _, m := range models {
		out = append(out, m.Provider+"/"+m.ID)
	}
	return out
}

// ProviderNameForEndpoint derives a stable logical provider name from a base URL.
func ProviderNameForEndpoint(baseURL string) string {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Host == "" {
		host := strings.TrimSpace(baseURL)
		host = strings.TrimPrefix(host, "https://")
		host = strings.TrimPrefix(host, "http://")
		if i := strings.Index(host, "/"); i >= 0 {
			host = host[:i]
		}
		return "free-" + sanitizeHost(host)
	}
	return "free-" + sanitizeHost(u.Host)
}

func sanitizeHost(host string) string {
	host = strings.ToLower(host)
	var b strings.Builder
	for _, r := range host {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '.' || r == '-':
			b.WriteByte('-')
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return "gateway"
	}
	return s
}

// IsFreeModelID reports whether a model ID is a free-tier SKU.
// Only IDs containing "free" (case-insensitive) count — e.g. deepseek-v4-flash-free.
func IsFreeModelID(modelID string) bool {
	return strings.Contains(strings.ToLower(strings.TrimSpace(modelID)), "free")
}

// modelIDFromRef extracts the model segment from "provider/model" or returns ref as-is.
func modelIDFromRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if _, model, ok := splitRef(ref); ok {
		return model
	}
	return ref
}

// FetchEndpoint pulls OpenAI-compatible /models from a free gateway.
// apiKey may be empty — many public gateways do not require auth.
// Only chat models whose IDs contain "free" are returned.
func FetchEndpoint(ctx context.Context, baseURL, apiKey string) ([]string, error) {
	baseURL = config.NormalizeOpenAIBaseURL(baseURL)
	if baseURL == "" {
		return nil, fmt.Errorf("free endpoint: empty base_url")
	}
	candidates, err := config.BuildModelFetchURLs(baseURL, "")
	if err != nil {
		return nil, err
	}
	var lastErr error
	for _, u := range candidates {
		models, err := openai.FetchModels(ctx, u, apiKey)
		if err == nil {
			filtered := make([]string, 0, len(models))
			for _, m := range models {
				if config.IsLikelyChatModel(m) && IsFreeModelID(m) {
					filtered = append(filtered, m)
				}
			}
			return filtered, nil
		}
		lastErr = err
		if !openai.IsModelFetchEndpointMiss(err) {
			break
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("free endpoint: no models")
	}
	return nil, lastErr
}

// RefreshEndpoints fetches all configured free endpoints and replaces the cache
// entries for those endpoints (other endpoints' models are kept).
func (p *FreePool) RefreshEndpoints(ctx context.Context, endpoints []FreeEndpoint, keyLookup func(env string) string) (added int, err error) {
	now := time.Now()
	var next []FreeModel
	keepOther := map[string]bool{}
	endpointSet := map[string]bool{}
	for _, ep := range endpoints {
		if base := config.NormalizeOpenAIBaseURL(ep.BaseURL); base != "" {
			endpointSet[base] = true
		}
	}
	p.mu.RLock()
	for _, m := range p.file.Models {
		base := config.NormalizeOpenAIBaseURL(m.Endpoint)
		if !endpointSet[base] {
			next = append(next, m)
			keepOther[m.Provider+"/"+m.ID+"@"+base] = true
		}
	}
	p.mu.RUnlock()

	var errs []string
	for _, ep := range endpoints {
		base := config.NormalizeOpenAIBaseURL(ep.BaseURL)
		if base == "" {
			continue
		}
		key := ""
		if ep.APIKeyEnv != "" && keyLookup != nil {
			key = keyLookup(ep.APIKeyEnv)
		}
		ids, ferr := FetchEndpoint(ctx, base, key)
		if ferr != nil {
			errs = append(errs, base+": "+ferr.Error())
			continue
		}
		prov := ProviderNameForEndpoint(base)
		for _, id := range ids {
			next = append(next, FreeModel{
				ID:        id,
				Endpoint:  base,
				Provider:  prov,
				FetchedAt: now,
				Status:    StatusOK,
			})
			added++
		}
	}

	p.mu.Lock()
	p.file.Models = next
	p.file.UpdatedAt = now
	p.mu.Unlock()
	if err := p.Save(); err != nil {
		return added, err
	}
	if len(errs) > 0 && added == 0 {
		return 0, fmt.Errorf("free endpoint refresh failed: %s", strings.Join(errs, "; "))
	}
	return added, nil
}

// AsProviderEntries synthesizes config.ProviderEntry values for boot/resolve.
// One entry per free endpoint that has at least one cached model.
func (p *FreePool) AsProviderEntries() []config.ProviderEntry {
	models := p.Models()
	byProv := map[string]*config.ProviderEntry{}
	order := []string{}
	for _, m := range models {
		e, ok := byProv[m.Provider]
		if !ok {
			e = &config.ProviderEntry{
				Name:    m.Provider,
				Kind:    "openai",
				BaseURL: m.Endpoint,
				Models:  nil,
				NoProxy: false,
			}
			byProv[m.Provider] = e
			order = append(order, m.Provider)
		}
		if !e.HasModel(m.ID) {
			e.Models = append(e.Models, m.ID)
		}
	}
	out := make([]config.ProviderEntry, 0, len(order))
	for _, name := range order {
		e := byProv[name]
		if len(e.Models) > 0 {
			e.Default = e.Models[0]
			e.Model = e.Models[0]
		}
		out = append(out, *e)
	}
	return out
}

// ResolveFreeRef finds a free model by "provider/model" or "model" across the pool.
func (p *FreePool) ResolveFreeRef(ref string) (FreeModel, bool) {
	ref = strings.TrimSpace(ref)
	models := p.Models()
	if prov, model, ok := splitRef(ref); ok {
		for _, m := range models {
			if m.Provider == prov && m.ID == model {
				return m, true
			}
		}
		// Also accept free/<model> as any endpoint offering that model (first match).
		if strings.HasPrefix(prov, "free") {
			for _, m := range models {
				if m.ID == model {
					return m, true
				}
			}
		}
	}
	for _, m := range models {
		if m.ID == ref {
			return m, true
		}
	}
	return FreeModel{}, false
}

func splitRef(ref string) (provider, model string, ok bool) {
	i := strings.Index(ref, "/")
	if i <= 0 || i >= len(ref)-1 {
		return "", "", false
	}
	return ref[:i], ref[i+1:], true
}

// APIKeyForEnv reads an API key from the environment (and loaded dotenv).
func APIKeyForEnv(env string) string {
	env = strings.TrimSpace(env)
	if env == "" {
		return ""
	}
	return os.Getenv(env)
}
