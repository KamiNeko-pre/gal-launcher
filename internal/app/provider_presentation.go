package app

import (
	"strings"

	"gal-launcher-v2/internal/domain"
)

// The webview may show that a key was configured, never the saved key itself.
const configuredSecret = "••••••••"

func privateProviderFields(p *domain.ProviderSettings) [5]*string {
	return [5]*string{&p.SteamGridDBAPIKey, &p.IGDBClientSecret, &p.BraveSearchAPIKey, &p.GoogleCSEAPIKey, &p.CoverGatewayToken}
}

func maskedProviders(p domain.ProviderSettings) domain.ProviderSettings {
	for _, field := range privateProviderFields(&p) {
		if *field != "" {
			*field = configuredSecret
		}
	}
	return p
}

func maskedPreferences(p domain.MachinePreferences, err error) (domain.MachinePreferences, error) {
	if err != nil {
		return domain.MachinePreferences{}, err
	}
	p.MetadataProviders = maskedProviders(p.MetadataProviders)
	return p, nil
}

func endpointKey(url string) string { return strings.TrimRight(strings.TrimSpace(url), "/") }

func mergeMaskedProviders(stored, next domain.ProviderSettings) domain.ProviderSettings {
	retainedToken := next.CoverGatewayToken == configuredSecret
	fields := privateProviderFields(&stored)
	for i, field := range privateProviderFields(&next) {
		if *field == configuredSecret {
			*field = *fields[i]
		}
	}
	// A retained credential belongs to its configured endpoint. Never send it
	// to a newly selected URL without the user entering a token for that URL.
	if endpointKey(next.CoverGatewayURL) != endpointKey(stored.CoverGatewayURL) && retainedToken {
		next.CoverGatewayToken = ""
	}
	return next
}
