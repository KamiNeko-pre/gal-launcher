package domain

import (
	"math"
	"sort"
)

// PatchMode controls how GamePatch treats manualFields and existing ratings.
type PatchMode string

const (
	// PatchModeManual records modified metadata fields into metadataManualFields.
	PatchModeManual PatchMode = "manual"
	// PatchModeMetadataRebind applies metadata enrichment while skipping manually locked fields.
	PatchModeMetadataRebind PatchMode = "metadata_rebind"
	// PatchModeMetadataRetranslate applies only translation fields and never wipes bgmScore/rating/manual fields.
	PatchModeMetadataRetranslate PatchMode = "metadata_retranslate"
	// PatchModeSystem applies internal/launcher fields without marking manualFields.
	PatchModeSystem PatchMode = "system"
)

// GamePatch specifies atomic field-level updates to a single Game.
type GamePatch struct {
	Mode                     PatchMode             `json:"mode,omitempty"`
	Title                    *string               `json:"title,omitempty"`
	OriginalTitle            *string               `json:"originalTitle,omitempty"`
	TitleAliases             *[]TitleAlias         `json:"titleAliases,omitempty"`
	LocalizedTitles          *LocalizedTitles      `json:"localizedTitles,omitempty"`
	PreferProviderName       *bool                 `json:"preferProviderName,omitempty"`
	Description              *string               `json:"description,omitempty"`
	DescriptionOriginal      *string               `json:"descriptionOriginal,omitempty"`
	DescriptionZh            *string               `json:"descriptionZh,omitempty"`
	TranslationStatus        *TranslationStatus    `json:"translationStatus,omitempty"`
	TranslationUpdatedAt     *string               `json:"translationUpdatedAt,omitempty"`
	DescriptionSourceHash    *string               `json:"descriptionSourceHash,omitempty"`
	MetadataSource           *string               `json:"metadataSource,omitempty"`
	MetadataSourceID         *string               `json:"metadataSourceId,omitempty"`
	MetadataConfidence       *float64              `json:"metadataConfidence,omitempty"`
	MetadataReviewCandidates *[]MetadataCandidate  `json:"metadataReviewCandidates,omitempty"`
	MetadataReviewQueuedAt   *string               `json:"metadataReviewQueuedAt,omitempty"`
	MetadataManualFields     *[]string             `json:"metadataManualFields,omitempty"`
	Developer                *string               `json:"developer,omitempty"`
	ReleaseDate              *string               `json:"releaseDate,omitempty"`
	InstallPath              *string               `json:"installPath,omitempty"`
	ExecutablePath           *string               `json:"executablePath,omitempty"`
	LaunchArguments          *string               `json:"launchArguments,omitempty"`
	AlternateLaunchPaths     *[]string             `json:"alternateLaunchPaths,omitempty"`
	LaunchIconDataUrl        *string               `json:"launchIconDataUrl,omitempty"`
	LaunchFileType           *LaunchFileType       `json:"launchFileType,omitempty"`
	LaunchTargetPath         *string               `json:"launchTargetPath,omitempty"`
	LaunchTargetArguments    *string               `json:"launchTargetArguments,omitempty"`
	LaunchTargetWorkingDir   *string               `json:"launchTargetWorkingDirectory,omitempty"`
	ISOPath                  *string               `json:"isoPath,omitempty"`
	ISOInternalPath          *string               `json:"isoInternalPath,omitempty"`
	ISOVolumeIndex           *int                  `json:"isoVolumeIndex,omitempty"`
	ISOVolumeLabel           *string               `json:"isoVolumeLabel,omitempty"`
	ISOVolumeFileSystem      *string               `json:"isoVolumeFileSystem,omitempty"`
	ISOPurpose               *ISOPurpose           `json:"isoPurpose,omitempty"`
	RunAsAdministrator       *bool                 `json:"runAsAdministrator,omitempty"`
	SavePaths                *[]string             `json:"savePaths,omitempty"`
	LocaleEmulator           *LocaleEmulatorConfig `json:"localeEmulator,omitempty"`
	MagpieEnabled            *bool                 `json:"magpieEnabled,omitempty"`
	MagpiePresetID           *MagpiePresetID       `json:"magpiePresetId,omitempty"`
	WorkingDirectory         *string               `json:"workingDirectory,omitempty"`
	CoverPath                *string               `json:"coverPath,omitempty"`
	BackgroundPath           *string               `json:"backgroundPath,omitempty"`
	HeroFit                  *HeroFitMode          `json:"heroFit,omitempty"`
	HeroFocalX               *float64              `json:"heroFocalX,omitempty"`
	HeroFocalY               *float64              `json:"heroFocalY,omitempty"`
	Status                   *GameStatus           `json:"status,omitempty"`
	Archived                 *bool                 `json:"archived,omitempty"`
	ArchivedInstallPath      *string               `json:"archivedInstallPath,omitempty"`
	ArchivedAt               *string               `json:"archivedAt,omitempty"`
	Nsfw                     *bool                 `json:"nsfw,omitempty"`
	ClearNsfw                bool                  `json:"clearNsfw,omitempty"`
	Tags                     *[]string             `json:"tags,omitempty"`
	Rating                   *float64              `json:"rating,omitempty"`
	RatingNote               *string               `json:"ratingNote,omitempty"`
	BgmScore                 *float64              `json:"bgmScore,omitempty"`
	BgmScoreCount            *int                  `json:"bgmScoreCount,omitempty"`
	BgmRank                  *int                  `json:"bgmRank,omitempty"`
	BgmID                    *int                  `json:"bgmId,omitempty"`
	BgmRatingStatus          *BgmRatingStatus      `json:"bgmRatingStatus,omitempty"`
	BgmRatingCheckedAt       *string               `json:"bgmRatingCheckedAt,omitempty"`
	BgmRatingLastAttemptAt   *string               `json:"bgmRatingLastAttemptAt,omitempty"`
	BgmRatingNextRetryAt     *string               `json:"bgmRatingNextRetryAt,omitempty"`
	SteamAppID               *int                  `json:"steamAppId,omitempty"`
	SteamPlaySeconds         *int64                `json:"steamPlaySeconds,omitempty"`
	SteamSyncedAt            *string               `json:"steamSyncedAt,omitempty"`
	BookshelfIDs             *[]string             `json:"bookshelfIds,omitempty"`
	UpdatedAt                *string               `json:"updatedAt,omitempty"`
}

// ApplyPatch applies patch onto game according to PatchMode semantics without
// mutating unrelated fields or wiping bgmScore during translation-only patches.
func ApplyPatch(game Game, patch GamePatch) (Game, error) {
	mode := patch.Mode
	if mode == "" {
		mode = PatchModeManual
	}
	if patch.Status != nil && !ValidGameStatus(*patch.Status) {
		return game, NewError(ErrValidation, "游戏状态无效: "+string(*patch.Status))
	}
	if patch.HeroFit != nil && !ValidHeroFitMode(*patch.HeroFit) {
		return game, NewError(ErrValidation, "主图填充模式无效: "+string(*patch.HeroFit))
	}

	next := game
	// Translation-only patch: update only translation outputs and keep all
	// core metadata, manual fields, and Bangumi ratings completely untouched.
	if mode == PatchModeMetadataRetranslate {
		if patch.DescriptionZh != nil {
			next.DescriptionZh = *patch.DescriptionZh
		}
		if patch.TranslationStatus != nil {
			next.TranslationStatus = *patch.TranslationStatus
		}
		if patch.TranslationUpdatedAt != nil {
			next.TranslationUpdatedAt = *patch.TranslationUpdatedAt
		}
		if patch.DescriptionSourceHash != nil {
			next.DescriptionSourceHash = *patch.DescriptionSourceHash
		}
		if patch.DescriptionOriginal != nil && !game.HasManualField("description") {
			next.DescriptionOriginal = *patch.DescriptionOriginal
		}
		if patch.UpdatedAt != nil {
			next.UpdatedAt = *patch.UpdatedAt
		}
		return next, nil
	}

	respectManual := mode == PatchModeMetadataRebind
	manualSet := make(map[string]struct{}, len(game.MetadataManualFields))
	for _, f := range game.MetadataManualFields {
		manualSet[f] = struct{}{}
	}
	markManual := func(field string) {
		if mode == PatchModeManual {
			manualSet[field] = struct{}{}
		}
	}
	canWrite := func(field string) bool {
		if !respectManual {
			return true
		}
		_, locked := manualSet[field]
		return !locked
	}

	if patch.Title != nil && canWrite("title") {
		next.Title = *patch.Title
		markManual("title")
	}
	if patch.OriginalTitle != nil && canWrite("originalTitle") {
		next.OriginalTitle = *patch.OriginalTitle
		markManual("originalTitle")
	}
	if patch.TitleAliases != nil && canWrite("titleAliases") {
		next.TitleAliases = append([]TitleAlias(nil), (*patch.TitleAliases)...)
		markManual("titleAliases")
	}
	if patch.LocalizedTitles != nil && canWrite("localizedTitles") {
		cp := *patch.LocalizedTitles
		next.LocalizedTitles = &cp
		markManual("localizedTitles")
	}
	if patch.PreferProviderName != nil {
		next.PreferProviderName = *patch.PreferProviderName
	}
	if patch.Description != nil && canWrite("description") {
		next.Description = *patch.Description
		markManual("description")
	}
	if patch.DescriptionOriginal != nil && canWrite("description") {
		next.DescriptionOriginal = *patch.DescriptionOriginal
	}
	if patch.DescriptionZh != nil && canWrite("descriptionZh") {
		next.DescriptionZh = *patch.DescriptionZh
		markManual("descriptionZh")
	}
	if patch.TranslationStatus != nil {
		next.TranslationStatus = *patch.TranslationStatus
	}
	if patch.TranslationUpdatedAt != nil {
		next.TranslationUpdatedAt = *patch.TranslationUpdatedAt
	}
	if patch.DescriptionSourceHash != nil {
		next.DescriptionSourceHash = *patch.DescriptionSourceHash
	}
	if patch.MetadataSource != nil {
		next.MetadataSource = *patch.MetadataSource
	}
	if patch.MetadataSourceID != nil {
		next.MetadataSourceID = *patch.MetadataSourceID
	}
	if patch.MetadataConfidence != nil {
		v := *patch.MetadataConfidence
		next.MetadataConfidence = &v
	}
	if patch.MetadataReviewCandidates != nil {
		next.MetadataReviewCandidates = append([]MetadataCandidate(nil), (*patch.MetadataReviewCandidates)...)
	}
	if patch.MetadataReviewQueuedAt != nil {
		next.MetadataReviewQueuedAt = *patch.MetadataReviewQueuedAt
	}
	if patch.Developer != nil && canWrite("developer") {
		next.Developer = *patch.Developer
		markManual("developer")
	}
	if patch.ReleaseDate != nil && canWrite("releaseDate") {
		next.ReleaseDate = *patch.ReleaseDate
		markManual("releaseDate")
	}
	if patch.InstallPath != nil {
		next.InstallPath = *patch.InstallPath
	}
	if patch.ExecutablePath != nil {
		next.ExecutablePath = *patch.ExecutablePath
	}
	if patch.LaunchArguments != nil {
		next.LaunchArguments = *patch.LaunchArguments
	}
	if patch.AlternateLaunchPaths != nil {
		next.AlternateLaunchPaths = append([]string(nil), (*patch.AlternateLaunchPaths)...)
	}
	if patch.LaunchIconDataUrl != nil {
		next.LaunchIconDataUrl = *patch.LaunchIconDataUrl
	}
	if patch.LaunchFileType != nil {
		next.LaunchFileType = *patch.LaunchFileType
	}
	if patch.LaunchTargetPath != nil {
		next.LaunchTargetPath = *patch.LaunchTargetPath
	}
	if patch.LaunchTargetArguments != nil {
		next.LaunchTargetArguments = *patch.LaunchTargetArguments
	}
	if patch.LaunchTargetWorkingDir != nil {
		next.LaunchTargetWorkingDir = *patch.LaunchTargetWorkingDir
	}
	if patch.ISOPath != nil {
		next.ISOPath = *patch.ISOPath
	}
	if patch.ISOInternalPath != nil {
		next.ISOInternalPath = *patch.ISOInternalPath
	}
	if patch.ISOVolumeIndex != nil {
		v := *patch.ISOVolumeIndex
		next.ISOVolumeIndex = &v
	}
	if patch.ISOVolumeLabel != nil {
		next.ISOVolumeLabel = *patch.ISOVolumeLabel
	}
	if patch.ISOVolumeFileSystem != nil {
		next.ISOVolumeFileSystem = *patch.ISOVolumeFileSystem
	}
	if patch.ISOPurpose != nil {
		next.ISOPurpose = *patch.ISOPurpose
	}
	if patch.RunAsAdministrator != nil {
		next.RunAsAdministrator = *patch.RunAsAdministrator
	}
	if patch.SavePaths != nil {
		next.SavePaths = append([]string(nil), (*patch.SavePaths)...)
	}
	if patch.LocaleEmulator != nil {
		cp := *patch.LocaleEmulator
		next.LocaleEmulator = &cp
	}
	if patch.MagpieEnabled != nil {
		next.MagpieEnabled = *patch.MagpieEnabled
	}
	if patch.MagpiePresetID != nil {
		next.MagpiePresetID = *patch.MagpiePresetID
	}
	if patch.WorkingDirectory != nil {
		next.WorkingDirectory = *patch.WorkingDirectory
	}
	if patch.CoverPath != nil && canWrite("coverPath") {
		next.CoverPath = *patch.CoverPath
		markManual("coverPath")
	}
	if patch.BackgroundPath != nil && canWrite("backgroundPath") {
		next.BackgroundPath = *patch.BackgroundPath
		markManual("backgroundPath")
	}
	if patch.HeroFit != nil {
		if *patch.HeroFit == HeroFitContain {
			next.HeroFit = ""
		} else {
			next.HeroFit = *patch.HeroFit
		}
	}
	if patch.HeroFocalX != nil && !math.IsNaN(*patch.HeroFocalX) && !math.IsInf(*patch.HeroFocalX, 0) {
		v := math.Round(math.Max(0, math.Min(100, *patch.HeroFocalX))*10) / 10
		next.HeroFocalX = &v
	}
	if patch.HeroFocalY != nil && !math.IsNaN(*patch.HeroFocalY) && !math.IsInf(*patch.HeroFocalY, 0) {
		v := math.Round(math.Max(0, math.Min(100, *patch.HeroFocalY))*10) / 10
		next.HeroFocalY = &v
	}
	if patch.Status != nil {
		next.Status = *patch.Status
	}
	if patch.Archived != nil {
		next.Archived = *patch.Archived
	}
	if patch.ArchivedInstallPath != nil && patch.Mode == PatchModeSystem {
		next.ArchivedInstallPath = *patch.ArchivedInstallPath
	}
	if patch.ArchivedAt != nil {
		next.ArchivedAt = *patch.ArchivedAt
	}
	if patch.ClearNsfw {
		next.Nsfw = nil
		delete(manualSet, "nsfw")
	} else if patch.Nsfw != nil && canWrite("nsfw") {
		v := *patch.Nsfw
		next.Nsfw = &v
		markManual("nsfw")
	}
	if patch.Tags != nil && canWrite("tags") {
		next.Tags = append([]string(nil), (*patch.Tags)...)
		markManual("tags")
	}
	if patch.Rating != nil {
		next.Rating = *patch.Rating
	}
	if patch.RatingNote != nil {
		next.RatingNote = *patch.RatingNote
	}
	if patch.BgmScore != nil {
		v := *patch.BgmScore
		next.BgmScore = &v
	}
	if patch.BgmScoreCount != nil {
		v := *patch.BgmScoreCount
		next.BgmScoreCount = &v
	}
	if patch.BgmRank != nil {
		v := *patch.BgmRank
		next.BgmRank = &v
	}
	if patch.BgmID != nil {
		v := *patch.BgmID
		next.BgmID = &v
	}
	if patch.BgmRatingStatus != nil {
		next.BgmRatingStatus = *patch.BgmRatingStatus
	}
	if patch.BgmRatingCheckedAt != nil {
		next.BgmRatingCheckedAt = *patch.BgmRatingCheckedAt
	}
	if patch.BgmRatingLastAttemptAt != nil {
		next.BgmRatingLastAttemptAt = *patch.BgmRatingLastAttemptAt
	}
	if patch.BgmRatingNextRetryAt != nil {
		next.BgmRatingNextRetryAt = *patch.BgmRatingNextRetryAt
	}
	if patch.SteamAppID != nil {
		next.SteamAppID = *patch.SteamAppID
	}
	if patch.SteamPlaySeconds != nil {
		next.SteamPlaySeconds = *patch.SteamPlaySeconds
	}
	if patch.SteamSyncedAt != nil {
		next.SteamSyncedAt = *patch.SteamSyncedAt
	}
	if patch.BookshelfIDs != nil {
		next.BookshelfIDs = append([]string(nil), (*patch.BookshelfIDs)...)
	}
	if patch.UpdatedAt != nil {
		next.UpdatedAt = *patch.UpdatedAt
	}

	if patch.MetadataManualFields != nil {
		next.MetadataManualFields = append([]string(nil), (*patch.MetadataManualFields)...)
	} else {
		merged := make([]string, 0, len(manualSet))
		for _, f := range game.MetadataManualFields {
			if _, ok := manualSet[f]; ok {
				merged = append(merged, f)
				delete(manualSet, f)
			}
		}
		added := make([]string, 0, len(manualSet))
		for f := range manualSet {
			added = append(added, f)
		}
		sort.Strings(added)
		merged = append(merged, added...)
		if len(merged) > 0 {
			next.MetadataManualFields = merged
		}
	}

	return next, nil
}
