package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"gal-launcher-v2/internal/domain"
)

// Only this versioned envelope is bound to the current Windows user. Keep
// non-secret provider settings in their ordinary, portable JSON representation.
const credentialEnvelope = "providerCredentialsDPAPIV1"

var secretKeys = [...]string{"steamGridDBApiKey", "igdbClientSecret", "braveSearchApiKey", "googleCseApiKey", "coverGatewayToken"}

func providerBindings(p *domain.ProviderSettings) [5]*string {
	return [5]*string{&p.SteamGridDBAPIKey, &p.IGDBClientSecret, &p.BraveSearchAPIKey, &p.GoogleCSEAPIKey, &p.CoverGatewayToken}
}

func credentialError() error {
	return domain.NewError(domain.ErrPrefsUnreadable, "无法使用当前 Windows 账户保护或解密资料源密钥，原设置未覆盖。请使用原电脑的原 Windows 账户打开；迁移电脑时可在原电脑导出便携书库，再在新电脑重新填写密钥。")
}

func providerUnlockError() error {
	return domain.WrapError(domain.ErrPrefsUnreadable, "provider-unlock", "当前 Windows 账户无法解密资料源密钥。可换回原电脑的原账户，或仅清除这五项密钥后重新填写；游戏和其他设置不受影响。", "", nil)
}

func credentialValues(p *domain.ProviderSettings) (out [5]string) {
	for i, v := range providerBindings(p) {
		out[i] = *v
	}
	return out
}

func stripSecretKeysFromDoc(doc map[string]json.RawMessage) error {
	for group, body := range doc {
		if !strings.EqualFold(group, "metadataProviders") {
			continue
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(body, &fields); err != nil || fields == nil {
			return credentialError()
		}
		for k := range fields {
			for _, secret := range secretKeys {
				if strings.EqualFold(k, secret) {
					delete(fields, k)
					break
				}
			}
		}
		stripped, err := json.Marshal(fields)
		if err != nil {
			return credentialError()
		}
		doc[group] = stripped
	}
	return nil
}

func writeMachinePreferencesTx(tx *sql.Tx, prefs domain.MachinePreferences) error {
	// A full replacement (including a legacy import) must not destroy an
	// existing credential envelope unreadable on this machine.
	if _, err := readMachinePreferencesTx(tx); err != nil {
		return err
	}
	values := credentialValues(&prefs.MetadataProviders)
	for _, v := range providerBindings(&prefs.MetadataProviders) {
		*v = ""
	}
	data, err := json.Marshal(prefs)
	if err != nil {
		return err
	}
	if values == ([5]string{}) {
		return setSettingTx(tx, settingKeyMachinePrefs, json.RawMessage(data))
	}
	return sealProviderDocument(tx, data, values)
}

// writeMachinePreferencesWithEnvelopeTx persists non-secret machine preferences while
// retaining an unreadable DPAPI credential envelope byte-for-byte.
func writeMachinePreferencesWithEnvelopeTx(tx *sql.Tx, prefs domain.MachinePreferences, lockedEnvelope json.RawMessage) error {
	if len(lockedEnvelope) == 0 {
		return writeMachinePreferencesTx(tx, prefs)
	}
	if credentialValues(&prefs.MetadataProviders) != ([5]string{}) {
		return providerUnlockError()
	}
	data, err := json.Marshal(prefs)
	if err != nil {
		return err
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil || doc == nil {
		return credentialError()
	}
	if err := stripSecretKeysFromDoc(doc); err != nil {
		return err
	}
	doc[credentialEnvelope] = lockedEnvelope
	return setSettingTx(tx, settingKeyMachinePrefs, doc)
}

// Round-trip before changing any row. For legacy rows edit the original JSON
// rather than serializing the typed preferences and losing unrelated fields.
func sealProviderDocument(tx *sql.Tx, data []byte, values [5]string) error {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil || doc == nil {
		return credentialError()
	}
	plain, err := json.Marshal(values)
	if err != nil {
		return credentialError()
	}
	cipher, err := protectProvider(string(plain))
	if err != nil || cipher == "" {
		return credentialError()
	}
	check, err := unprotectProvider(cipher)
	if err != nil || check != string(plain) {
		return credentialError()
	}
	if err := stripSecretKeysFromDoc(doc); err != nil {
		return err
	}
	encoded, err := json.Marshal(cipher)
	if err != nil {
		return credentialError()
	}
	doc[credentialEnvelope] = encoded
	return setSettingTx(tx, settingKeyMachinePrefs, doc)
}

func unlockProviderDocument(tx *sql.Tx, data []byte, prefs *domain.MachinePreferences, requireCredentials bool) (json.RawMessage, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil || doc == nil {
		return nil, credentialError()
	}
	legacy := credentialValues(&prefs.MetadataProviders)
	field, encrypted := doc[credentialEnvelope]
	if !encrypted {
		if legacy == ([5]string{}) {
			return nil, nil
		}
		return nil, sealProviderDocument(tx, data, legacy)
	}
	var cipher string
	if err := json.Unmarshal(field, &cipher); err != nil || cipher == "" || legacy != ([5]string{}) {
		return nil, credentialError()
	}
	plain, err := unprotectProvider(cipher)
	if err != nil {
		if requireCredentials {
			return nil, providerUnlockError()
		}
		// Non-provider callers (launching games, UI theme/language, integration paths,
		// keyless providers) must keep working while preserving the unreadable envelope.
		return append(json.RawMessage(nil), field...), nil
	}
	var values []string
	if err := json.Unmarshal([]byte(plain), &values); err != nil || len(values) != len(secretKeys) {
		return nil, credentialError()
	}
	for i, target := range providerBindings(&prefs.MetadataProviders) {
		*target = values[i]
	}
	return nil, nil
}

// ResetUnreadableProviderCredentials is an explicit recovery step, never a
// read fallback. Refuse to remove readable credentials or legacy cleartext.
func (r *Repository) ResetUnreadableProviderCredentials(ctx context.Context) error {
	return r.withTx(ctx, func(tx *sql.Tx) error {
		raw, ok, err := getSettingTx(tx, settingKeyMachinePrefs)
		if err != nil || !ok {
			return err
		}
		var doc map[string]json.RawMessage
		var prefs domain.MachinePreferences
		var cipher string
		if json.Unmarshal([]byte(raw), &doc) != nil || json.Unmarshal([]byte(raw), &prefs) != nil ||
			json.Unmarshal(doc[credentialEnvelope], &cipher) != nil || cipher == "" || credentialValues(&prefs.MetadataProviders) != ([5]string{}) {
			return domain.NewError(domain.ErrConflict, "当前设置没有可单独重置的加密密钥，未作任何修改。")
		}
		if _, err := unprotectProvider(cipher); err == nil {
			return domain.NewError(domain.ErrConflict, "当前账户已能解密，未删除密钥。请重新读取设置。")
		}
		delete(doc, credentialEnvelope)
		return setSettingTx(tx, settingKeyMachinePrefs, doc)
	})
}
