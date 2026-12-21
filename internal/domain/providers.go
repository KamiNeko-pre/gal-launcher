package domain

import (
	"sort"
	"strings"
)

// MetadataCapability identifies a metadata provider capability.
type MetadataCapability string

const (
	CapabilityBasic       MetadataCapability = "basic"
	CapabilityRating      MetadataCapability = "rating"
	CapabilityImage       MetadataCapability = "image"
	CapabilityTranslation MetadataCapability = "translation"
)

// ProviderDefinition describes a built-in metadata or cover provider.
type ProviderDefinition struct {
	ID           string               `json:"id"`
	Label        string               `json:"label"`
	Capabilities []MetadataCapability `json:"capabilities"`
	BuiltIn      bool                 `json:"builtIn"`
}

// DefaultProviders lists the built-in metadata providers and their capabilities.
var DefaultProviders = []ProviderDefinition{
	{ID: "vndb", Label: "VNDB", Capabilities: []MetadataCapability{CapabilityBasic, CapabilityImage, CapabilityTranslation}, BuiltIn: true},
	{ID: "ymgal", Label: "月幕 Galgame", Capabilities: []MetadataCapability{CapabilityBasic, CapabilityImage}, BuiltIn: true},
	{ID: "bangumi", Label: "Bangumi", Capabilities: []MetadataCapability{CapabilityBasic, CapabilityRating, CapabilityImage, CapabilityTranslation}, BuiltIn: true},
	{ID: "steam", Label: "Steam", Capabilities: []MetadataCapability{CapabilityBasic, CapabilityImage}, BuiltIn: true},
	{ID: "community", Label: "社区信息", Capabilities: []MetadataCapability{CapabilityBasic, CapabilityImage}, BuiltIn: true},
	{ID: "steamgriddb", Label: "SteamGridDB", Capabilities: []MetadataCapability{CapabilityImage}, BuiltIn: true},
	{ID: "cngal", Label: "CnGal 资料站", Capabilities: []MetadataCapability{CapabilityImage}, BuiltIn: true},
	{ID: "igdb", Label: "IGDB", Capabilities: []MetadataCapability{CapabilityImage}, BuiltIn: true},
}

// ProviderSettings stores user enable/disable, priority, per-capability toggles,
// optional user-supplied third-party keys, and optional self-hosted cover gateway config.
type ProviderSettings struct {
	Disabled          []string                        `json:"disabled"`
	Priority          map[string]int                  `json:"priority"`
	CapabilityOff     map[string][]MetadataCapability `json:"capabilityOff"`
	SteamGridDBAPIKey string                          `json:"steamGridDBApiKey,omitempty"`
	IGDBClientID      string                          `json:"igdbClientId,omitempty"`
	IGDBClientSecret  string                          `json:"igdbClientSecret,omitempty"`
	BraveSearchAPIKey string                          `json:"braveSearchApiKey,omitempty"`
	GoogleCSEAPIKey   string                          `json:"googleCseApiKey,omitempty"`
	GoogleCSECX       string                          `json:"googleCseCx,omitempty"`
	CoverGatewayURL   string                          `json:"coverGatewayUrl,omitempty"`
	CoverGatewayToken string                          `json:"coverGatewayToken,omitempty"`
}

// GatewayHealthStatus summarizes a live health check against a self-hosted cover gateway.
type GatewayHealthStatus struct {
	OK            bool            `json:"ok"`
	URL           string          `json:"url"`
	Version       string          `json:"version,omitempty"`
	LatencyMs     int64           `json:"latencyMs"`
	Capabilities  map[string]bool `json:"capabilities,omitempty"`
	CachedEntries int             `json:"cachedEntries,omitempty"`
	CachedAssets  int             `json:"cachedAssets,omitempty"`
	Message       string          `json:"message,omitempty"`
}

// DefaultProviderSettings returns an initialized ProviderSettings with all defaults enabled.
func DefaultProviderSettings() ProviderSettings {
	return ProviderSettings{
		Disabled:      []string{},
		Priority:      map[string]int{},
		CapabilityOff: map[string][]MetadataCapability{},
	}
}

// NormalizeProviderSettings strips unknown provider IDs/capabilities and deduplicates slices.
func NormalizeProviderSettings(input ProviderSettings) ProviderSettings {
	known := make(map[string]ProviderDefinition, len(DefaultProviders))
	for _, p := range DefaultProviders {
		known[p.ID] = p
	}
	validCap := map[MetadataCapability]bool{
		CapabilityBasic:       true,
		CapabilityRating:      true,
		CapabilityImage:       true,
		CapabilityTranslation: true,
	}

	out := DefaultProviderSettings()
	out.SteamGridDBAPIKey = strings.TrimSpace(input.SteamGridDBAPIKey)
	out.IGDBClientID = strings.TrimSpace(input.IGDBClientID)
	out.IGDBClientSecret = strings.TrimSpace(input.IGDBClientSecret)
	out.BraveSearchAPIKey = strings.TrimSpace(input.BraveSearchAPIKey)
	out.GoogleCSEAPIKey = strings.TrimSpace(input.GoogleCSEAPIKey)
	out.GoogleCSECX = strings.TrimSpace(input.GoogleCSECX)
	out.CoverGatewayURL = strings.TrimRight(strings.TrimSpace(input.CoverGatewayURL), "/")
	out.CoverGatewayToken = strings.TrimSpace(input.CoverGatewayToken)
	seenDisabled := make(map[string]struct{})
	for _, id := range input.Disabled {
		if _, ok := known[id]; ok {
			if _, dup := seenDisabled[id]; !dup {
				seenDisabled[id] = struct{}{}
				out.Disabled = append(out.Disabled, id)
			}
		}
	}
	for id, rank := range input.Priority {
		if _, ok := known[id]; ok {
			out.Priority[id] = rank
		}
	}
	for id, caps := range input.CapabilityOff {
		if _, ok := known[id]; !ok {
			continue
		}
		seenCap := make(map[MetadataCapability]struct{})
		clean := make([]MetadataCapability, 0, len(caps))
		for _, c := range caps {
			if validCap[c] {
				if _, dup := seenCap[c]; !dup {
					seenCap[c] = struct{}{}
					clean = append(clean, c)
				}
			}
		}
		out.CapabilityOff[id] = clean
	}
	return out
}

// CanProviderServe reports whether providerID is enabled and permitted for capability.
func CanProviderServe(settings ProviderSettings, providerID string, capability MetadataCapability) bool {
	norm := NormalizeProviderSettings(settings)
	for _, d := range norm.Disabled {
		if d == providerID {
			return false
		}
	}
	var def *ProviderDefinition
	for i := range DefaultProviders {
		if DefaultProviders[i].ID == providerID {
			def = &DefaultProviders[i]
			break
		}
	}
	if def == nil {
		return false
	}
	supported := false
	for _, c := range def.Capabilities {
		if c == capability {
			supported = true
			break
		}
	}
	if !supported {
		return false
	}
	for _, off := range norm.CapabilityOff[providerID] {
		if off == capability {
			return false
		}
	}
	return true
}

// ActiveProvidersFor returns enabled providers capable of capability sorted by priority.
func ActiveProvidersFor(settings ProviderSettings, capability MetadataCapability) []ProviderDefinition {
	norm := NormalizeProviderSettings(settings)
	defaultIdx := make(map[string]int, len(DefaultProviders))
	var active []ProviderDefinition
	for i, p := range DefaultProviders {
		defaultIdx[p.ID] = i
		if capability == "" {
			disabled := false
			for _, d := range norm.Disabled {
				if d == p.ID {
					disabled = true
					break
				}
			}
			if !disabled {
				active = append(active, p)
			}
			continue
		}
		if CanProviderServe(norm, p.ID, capability) {
			active = append(active, p)
		}
	}
	sort.SliceStable(active, func(i, j int) bool {
		ri, oki := norm.Priority[active[i].ID]
		if !oki {
			ri = defaultIdx[active[i].ID]
		}
		rj, okj := norm.Priority[active[j].ID]
		if !okj {
			rj = defaultIdx[active[j].ID]
		}
		if ri != rj {
			return ri < rj
		}
		return active[i].ID < active[j].ID
	})
	return active
}

// MetadataQueueStatus tracks the lifecycle of a persisted metadata queue item.
type MetadataQueueStatus string

const (
	QueueStatusPending       MetadataQueueStatus = "pending"
	QueueStatusProcessing    MetadataQueueStatus = "processing"
	QueueStatusAutoCompleted MetadataQueueStatus = "auto-completed"
	QueueStatusReview        MetadataQueueStatus = "review"
	QueueStatusUnmatched     MetadataQueueStatus = "unmatched"
	QueueStatusFailed        MetadataQueueStatus = "failed"
)

// MetadataCandidate describes a candidate match returned by metadata providers.
type MetadataCandidate struct {
	Source             string  `json:"source"`
	ProviderID         string  `json:"providerId,omitempty"`
	SourceID           string  `json:"sourceId"`
	Confidence         float64 `json:"confidence"`
	MatchedQuery       string  `json:"matchedQuery,omitempty"`
	Title              string  `json:"title"`
	OriginalTitle      string  `json:"originalTitle"`
	Developer          string  `json:"developer"`
	ReleaseDate        string  `json:"releaseDate"`
	DescriptionPreview string  `json:"descriptionPreview"`
	CoverURL           string  `json:"coverUrl"`
}

// CoverCandidate describes a cover image candidate from local or remote sources.
type CoverCandidate struct {
	ID         string  `json:"id"`
	ProviderID string  `json:"providerId,omitempty"`
	Title      string  `json:"title"`
	Source     string  `json:"source"`
	Path       string  `json:"path"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	Score      float64 `json:"score"`
	Reason     string  `json:"reason"`
}

// BulkMetadataEnrichmentResult stores the result payload of a metadata queue task.
type BulkMetadataEnrichmentResult struct {
	Kind       string              `json:"kind"` // apply | review | unmatched
	Metadata   *GamePatch          `json:"metadata,omitempty"`
	Candidates []MetadataCandidate `json:"candidates,omitempty"`
	Confidence float64             `json:"confidence,omitempty"`
}

// MetadataQueueError records a task failure code and message.
type MetadataQueueError struct {
	Message string `json:"message"`
	Code    string `json:"code,omitempty"`
}

// MetadataQueueTask represents a persisted background metadata task.
type MetadataQueueTask struct {
	ID          string                        `json:"id"`
	GameID      string                        `json:"gameId"`
	Status      MetadataQueueStatus           `json:"status"`
	Result      *BulkMetadataEnrichmentResult `json:"result,omitempty"`
	Error       *MetadataQueueError           `json:"error,omitempty"`
	CreatedAt   string                        `json:"createdAt,omitempty"`
	UpdatedAt   string                        `json:"updatedAt,omitempty"`
	RecoveredAt string                        `json:"recoveredAt,omitempty"`
}

// MetadataQueueSummary summarizes task counts across the metadata queue.
type MetadataQueueSummary struct {
	Total         int  `json:"total"`
	Processed     int  `json:"processed"`
	AutoCompleted int  `json:"autoCompleted"`
	Review        int  `json:"review"`
	Unmatched     int  `json:"unmatched"`
	Failed        int  `json:"failed"`
	Remaining     int  `json:"remaining"`
	Pending       int  `json:"pending"`
	Processing    int  `json:"processing"`
	Cancelled     bool `json:"cancelled,omitempty"`
}

// SummarizeMetadataTasks computes aggregate summary counts for a task slice.
func SummarizeMetadataTasks(tasks []MetadataQueueTask) MetadataQueueSummary {
	var s MetadataQueueSummary
	s.Total = len(tasks)
	for _, t := range tasks {
		switch t.Status {
		case QueueStatusAutoCompleted:
			s.AutoCompleted++
		case QueueStatusReview:
			s.Review++
		case QueueStatusUnmatched:
			s.Unmatched++
		case QueueStatusFailed:
			s.Failed++
		case QueueStatusPending:
			s.Pending++
		case QueueStatusProcessing:
			s.Processing++
		}
	}
	s.Processed = s.AutoCompleted + s.Review + s.Unmatched + s.Failed
	s.Remaining = s.Pending + s.Processing
	return s
}

// SourceFailureDiagnostic describes a single source failure during cover or metadata search.
type SourceFailureDiagnostic struct {
	Source  string `json:"source"`
	Status  string `json:"status"` // failed | timeout | rate_limited | auth_failed | disabled
	Message string `json:"message"`
}

// SearchDiagnosticsEvent is emitted via cover:searchDiagnostics / metadata:searchDiagnostics.
type SearchDiagnosticsEvent struct {
	GameID           string                    `json:"gameId"`
	Scope            string                    `json:"scope"` // cover | metadata
	TotalSources     int                       `json:"totalSources"`
	SucceededSources int                       `json:"succeededSources"`
	FailedSources    []SourceFailureDiagnostic `json:"failedSources"`
}
