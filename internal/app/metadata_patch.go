package app

import "gal-launcher-v2/internal/domain"

func pickedToPatch(p PickedLaunchFile, mode domain.PatchMode, source, sourceID string) domain.GamePatch {
	patch := domain.GamePatch{Mode: mode}
	if p.Title != "" {
		v := p.Title
		patch.Title = &v
	}
	if p.OriginalTitle != "" {
		v := p.OriginalTitle
		patch.OriginalTitle = &v
	}
	if p.TitleAliases != nil {
		v := append([]domain.TitleAlias(nil), p.TitleAliases...)
		patch.TitleAliases = &v
	}
	if p.LocalizedTitles != nil {
		v := *p.LocalizedTitles
		patch.LocalizedTitles = &v
	}
	if p.Description != "" {
		v := p.Description
		patch.Description = &v
	}
	if p.DescriptionOriginal != "" {
		v := p.DescriptionOriginal
		patch.DescriptionOriginal = &v
	}
	if p.DescriptionZh != "" {
		v := p.DescriptionZh
		patch.DescriptionZh = &v
	}
	if p.TranslationStatus != "" {
		v := p.TranslationStatus
		patch.TranslationStatus = &v
	}
	if p.TranslationUpdatedAt != "" {
		v := p.TranslationUpdatedAt
		patch.TranslationUpdatedAt = &v
	}
	if p.DescriptionSourceHash != "" {
		v := p.DescriptionSourceHash
		patch.DescriptionSourceHash = &v
	}
	if source != "" {
		patch.MetadataSource = &source
	} else if p.MetadataSource != "" {
		v := p.MetadataSource
		patch.MetadataSource = &v
	}
	if sourceID != "" {
		patch.MetadataSourceID = &sourceID
	} else if p.MetadataSourceID != "" {
		v := p.MetadataSourceID
		patch.MetadataSourceID = &v
	}
	if p.MetadataConfidence != nil {
		v := *p.MetadataConfidence
		patch.MetadataConfidence = &v
	}
	if p.Developer != "" {
		v := p.Developer
		patch.Developer = &v
	}
	if p.ReleaseDate != "" {
		v := p.ReleaseDate
		patch.ReleaseDate = &v
	}
	if p.CoverPath != "" {
		v := p.CoverPath
		patch.CoverPath = &v
	}
	if p.BackgroundPath != "" {
		v := p.BackgroundPath
		patch.BackgroundPath = &v
	}
	if p.Tags != nil {
		v := append([]string(nil), p.Tags...)
		patch.Tags = &v
	}
	return patch
}
