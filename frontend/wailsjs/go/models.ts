export namespace app {
	
	export class PickedLaunchFile {
	    title: string;
	    originalTitle?: string;
	    titleAliases?: domain.TitleAlias[];
	    localizedTitles?: domain.LocalizedTitles;
	    description?: string;
	    descriptionOriginal?: string;
	    descriptionZh?: string;
	    translationStatus?: string;
	    translationUpdatedAt?: string;
	    descriptionSourceHash?: string;
	    metadataSource?: string;
	    metadataSourceId?: string;
	    metadataConfidence?: number;
	    developer?: string;
	    releaseDate?: string;
	    coverPath?: string;
	    backgroundPath?: string;
	    tags?: string[];
	    executablePath: string;
	    alternateLaunchPaths?: string[];
	    installPath: string;
	    workingDirectory: string;
	    isoPath?: string;
	    isoInternalPath?: string;
	    isoVolumeIndex?: number;
	    isoVolumeLabel?: string;
	    isoVolumeFileSystem?: string;
	    isoPurpose?: string;
	    launchIconDataUrl?: string;
	    launchFileType?: string;
	    launchTargetPath?: string;
	    launchTargetArguments?: string;
	    launchTargetWorkingDirectory?: string;
	    dedupeByFolder?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PickedLaunchFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.originalTitle = source["originalTitle"];
	        this.titleAliases = this.convertValues(source["titleAliases"], domain.TitleAlias);
	        this.localizedTitles = this.convertValues(source["localizedTitles"], domain.LocalizedTitles);
	        this.description = source["description"];
	        this.descriptionOriginal = source["descriptionOriginal"];
	        this.descriptionZh = source["descriptionZh"];
	        this.translationStatus = source["translationStatus"];
	        this.translationUpdatedAt = source["translationUpdatedAt"];
	        this.descriptionSourceHash = source["descriptionSourceHash"];
	        this.metadataSource = source["metadataSource"];
	        this.metadataSourceId = source["metadataSourceId"];
	        this.metadataConfidence = source["metadataConfidence"];
	        this.developer = source["developer"];
	        this.releaseDate = source["releaseDate"];
	        this.coverPath = source["coverPath"];
	        this.backgroundPath = source["backgroundPath"];
	        this.tags = source["tags"];
	        this.executablePath = source["executablePath"];
	        this.alternateLaunchPaths = source["alternateLaunchPaths"];
	        this.installPath = source["installPath"];
	        this.workingDirectory = source["workingDirectory"];
	        this.isoPath = source["isoPath"];
	        this.isoInternalPath = source["isoInternalPath"];
	        this.isoVolumeIndex = source["isoVolumeIndex"];
	        this.isoVolumeLabel = source["isoVolumeLabel"];
	        this.isoVolumeFileSystem = source["isoVolumeFileSystem"];
	        this.isoPurpose = source["isoPurpose"];
	        this.launchIconDataUrl = source["launchIconDataUrl"];
	        this.launchFileType = source["launchFileType"];
	        this.launchTargetPath = source["launchTargetPath"];
	        this.launchTargetArguments = source["launchTargetArguments"];
	        this.launchTargetWorkingDirectory = source["launchTargetWorkingDirectory"];
	        this.dedupeByFolder = source["dedupeByFolder"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ApplyMetadataPatchRequest {
	    gameId: string;
	    source: string;
	    sourceId?: string;
	    mode: string;
	    hydrate?: boolean;
	    patch?: PickedLaunchFile;
	
	    static createFrom(source: any = {}) {
	        return new ApplyMetadataPatchRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.gameId = source["gameId"];
	        this.source = source["source"];
	        this.sourceId = source["sourceId"];
	        this.mode = source["mode"];
	        this.hydrate = source["hydrate"];
	        this.patch = this.convertValues(source["patch"], PickedLaunchFile);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ArchiveGameRequest {
	    gameId: string;
	    pinSave: boolean;
	    saveNote?: string;
	    moveFilesToRecycleBin: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ArchiveGameRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.gameId = source["gameId"];
	        this.pinSave = source["pinSave"];
	        this.saveNote = source["saveNote"];
	        this.moveFilesToRecycleBin = source["moveFilesToRecycleBin"];
	    }
	}
	export class ArchiveGameResult {
	    game: domain.Game;
	    backup?: domain.SaveBackup;
	    movedToRecycleBin: boolean;
	    recycleWarning?: string;
	
	    static createFrom(source: any = {}) {
	        return new ArchiveGameResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.game = this.convertValues(source["game"], domain.Game);
	        this.backup = this.convertValues(source["backup"], domain.SaveBackup);
	        this.movedToRecycleBin = source["movedToRecycleBin"];
	        this.recycleWarning = source["recycleWarning"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ArchiveRemoteCoverFailure {
	    gameId?: string;
	    gameTitle?: string;
	    field?: string;
	    url: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new ArchiveRemoteCoverFailure(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.gameId = source["gameId"];
	        this.gameTitle = source["gameTitle"];
	        this.field = source["field"];
	        this.url = source["url"];
	        this.reason = source["reason"];
	    }
	}
	export class ArchiveRemoteCoversResult {
	    archived: number;
	    failed: number;
	    updatedGames: number;
	    failures?: ArchiveRemoteCoverFailure[];
	
	    static createFrom(source: any = {}) {
	        return new ArchiveRemoteCoversResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.archived = source["archived"];
	        this.failed = source["failed"];
	        this.updatedGames = source["updatedGames"];
	        this.failures = this.convertValues(source["failures"], ArchiveRemoteCoverFailure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ImportItemFailure {
	    index: number;
	    path: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new ImportItemFailure(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.path = source["path"];
	        this.reason = source["reason"];
	    }
	}
	export class ImportBatchResult {
	    games: domain.Game[];
	    failures: ImportItemFailure[];
	
	    static createFrom(source: any = {}) {
	        return new ImportBatchResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.games = this.convertValues(source["games"], domain.Game);
	        this.failures = this.convertValues(source["failures"], ImportItemFailure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ImportDroppedResult {
	    failures?: ImportItemFailure[];
	    games: domain.Game[];
	    scanResult?: domain.LaunchScanResult;
	
	    static createFrom(source: any = {}) {
	        return new ImportDroppedResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.failures = this.convertValues(source["failures"], ImportItemFailure);
	        this.games = this.convertValues(source["games"], domain.Game);
	        this.scanResult = this.convertValues(source["scanResult"], domain.LaunchScanResult);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class LLMTranslatorSettings {
	    enabled: boolean;
	    endpoint: string;
	    model: string;
	    hasApiKey: boolean;
	    targetLanguage?: string;
	    timeoutMs?: number;
	
	    static createFrom(source: any = {}) {
	        return new LLMTranslatorSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.endpoint = source["endpoint"];
	        this.model = source["model"];
	        this.hasApiKey = source["hasApiKey"];
	        this.targetLanguage = source["targetLanguage"];
	        this.timeoutMs = source["timeoutMs"];
	    }
	}
	export class LegacyLibraryDetection {
	    found: boolean;
	    userDataDir?: string;
	    gamesFilePath?: string;
	    gameCount?: number;
	    bookshelfCount?: number;
	    sessionCount?: number;
	
	    static createFrom(source: any = {}) {
	        return new LegacyLibraryDetection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.found = source["found"];
	        this.userDataDir = source["userDataDir"];
	        this.gamesFilePath = source["gamesFilePath"];
	        this.gameCount = source["gameCount"];
	        this.bookshelfCount = source["bookshelfCount"];
	        this.sessionCount = source["sessionCount"];
	    }
	}
	export class LibraryLoadResult {
	    version: number;
	    revision?: number;
	    games: domain.Game[];
	    bookshelves: domain.Bookshelf[];
	    recentlyRemoved?: domain.RecentlyRemovedEntry[];
	    collectionPreferences?: Record<string, domain.CollectionPreference>;
	    recoveredSessions?: domain.RecoveredSession[];
	    state?: string;
	    code?: string;
	    kind?: string;
	    message?: string;
	    path?: string;
	
	    static createFrom(source: any = {}) {
	        return new LibraryLoadResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.revision = source["revision"];
	        this.games = this.convertValues(source["games"], domain.Game);
	        this.bookshelves = this.convertValues(source["bookshelves"], domain.Bookshelf);
	        this.recentlyRemoved = this.convertValues(source["recentlyRemoved"], domain.RecentlyRemovedEntry);
	        this.collectionPreferences = this.convertValues(source["collectionPreferences"], domain.CollectionPreference, true);
	        this.recoveredSessions = this.convertValues(source["recoveredSessions"], domain.RecoveredSession);
	        this.state = source["state"];
	        this.code = source["code"];
	        this.kind = source["kind"];
	        this.message = source["message"];
	        this.path = source["path"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LibraryStatus {
	    state: string;
	    code?: string;
	    kind?: string;
	    message?: string;
	    path?: string;
	
	    static createFrom(source: any = {}) {
	        return new LibraryStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.code = source["code"];
	        this.kind = source["kind"];
	        this.message = source["message"];
	        this.path = source["path"];
	    }
	}
	export class UpdateSettingsPatch {
	    autoCheck?: boolean;
	    ignoredVersion?: string;
	    customMirrorBase?: string;
	
	    static createFrom(source: any = {}) {
	        return new UpdateSettingsPatch(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.autoCheck = source["autoCheck"];
	        this.ignoredVersion = source["ignoredVersion"];
	        this.customMirrorBase = source["customMirrorBase"];
	    }
	}
	export class MachinePreferencesPatch {
	    themeId?: string;
	    displayLanguage?: string;
	    startFullscreen?: boolean;
	    collectionScope?: string;
	    collectionBookshelfId?: string;
	    privacy?: domain.PrivacySettings;
	    metadataProviders?: domain.ProviderSettings;
	    integrationSettings?: domain.IntegrationSettings;
	    update?: UpdateSettingsPatch;
	
	    static createFrom(source: any = {}) {
	        return new MachinePreferencesPatch(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.themeId = source["themeId"];
	        this.displayLanguage = source["displayLanguage"];
	        this.startFullscreen = source["startFullscreen"];
	        this.collectionScope = source["collectionScope"];
	        this.collectionBookshelfId = source["collectionBookshelfId"];
	        this.privacy = this.convertValues(source["privacy"], domain.PrivacySettings);
	        this.metadataProviders = this.convertValues(source["metadataProviders"], domain.ProviderSettings);
	        this.integrationSettings = this.convertValues(source["integrationSettings"], domain.IntegrationSettings);
	        this.update = this.convertValues(source["update"], UpdateSettingsPatch);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MagpieSessionStatus {
	    gameId: string;
	    sessionId: string;
	    code: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new MagpieSessionStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.gameId = source["gameId"];
	        this.sessionId = source["sessionId"];
	        this.code = source["code"];
	        this.message = source["message"];
	    }
	}
	export class MetadataQueueState {
	    summary: domain.MetadataQueueSummary;
	    tasks: domain.MetadataQueueTask[];
	
	    static createFrom(source: any = {}) {
	        return new MetadataQueueState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.summary = this.convertValues(source["summary"], domain.MetadataQueueSummary);
	        this.tasks = this.convertValues(source["tasks"], domain.MetadataQueueTask);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class OpenBangumiResult {
	    game: domain.Game;
	    url: string;
	    matched: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new OpenBangumiResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.game = this.convertValues(source["game"], domain.Game);
	        this.url = source["url"];
	        this.matched = source["matched"];
	        this.error = source["error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class PlayTimeAdjustmentPayload {
	    gameId: string;
	    targetSeconds?: number;
	    clear?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PlayTimeAdjustmentPayload(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.gameId = source["gameId"];
	        this.targetSeconds = source["targetSeconds"];
	        this.clear = source["clear"];
	    }
	}
	export class PortableBackupExportResponse {
	    filePath: string;
	    copied: number;
	    missing: string[];
	
	    static createFrom(source: any = {}) {
	        return new PortableBackupExportResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.filePath = source["filePath"];
	        this.copied = source["copied"];
	        this.missing = source["missing"];
	    }
	}
	export class PortableBackupImportResponse {
	    snapshot: LibraryLoadResult;
	    restored: number;
	    missing: string[];
	    missingGameIds?: string[];
	    preRestoreBackupPath?: string;
	
	    static createFrom(source: any = {}) {
	        return new PortableBackupImportResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.snapshot = this.convertValues(source["snapshot"], LibraryLoadResult);
	        this.restored = source["restored"];
	        this.missing = source["missing"];
	        this.missingGameIds = source["missingGameIds"];
	        this.preRestoreBackupPath = source["preRestoreBackupPath"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ProviderSettingsPatch {
	    disabled?: string[];
	    priority?: Record<string, number>;
	    capabilityOff?: Record<string, Array<string>>;
	    steamGridDBApiKey?: string;
	    igdbClientId?: string;
	    igdbClientSecret?: string;
	    braveSearchApiKey?: string;
	    googleCseApiKey?: string;
	    googleCseCx?: string;
	    coverGatewayUrl?: string;
	    coverGatewayToken?: string;
	
	    static createFrom(source: any = {}) {
	        return new ProviderSettingsPatch(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.disabled = source["disabled"];
	        this.priority = source["priority"];
	        this.capabilityOff = source["capabilityOff"];
	        this.steamGridDBApiKey = source["steamGridDBApiKey"];
	        this.igdbClientId = source["igdbClientId"];
	        this.igdbClientSecret = source["igdbClientSecret"];
	        this.braveSearchApiKey = source["braveSearchApiKey"];
	        this.googleCseApiKey = source["googleCseApiKey"];
	        this.googleCseCx = source["googleCseCx"];
	        this.coverGatewayUrl = source["coverGatewayUrl"];
	        this.coverGatewayToken = source["coverGatewayToken"];
	    }
	}
	export class ProviderSettingsResponse {
	    ok: boolean;
	    configured: boolean;
	    settings: domain.ProviderSettings;
	
	    static createFrom(source: any = {}) {
	        return new ProviderSettingsResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.configured = source["configured"];
	        this.settings = this.convertValues(source["settings"], domain.ProviderSettings);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ProviderSettingsSaveResponse {
	    ok: boolean;
	    settings: domain.ProviderSettings;
	
	    static createFrom(source: any = {}) {
	        return new ProviderSettingsSaveResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.settings = this.convertValues(source["settings"], domain.ProviderSettings);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RebindPreviewRow {
	    id: string;
	    title: string;
	    oldPath: string;
	    newPath: string;
	    reason: string;
	    updatedAt: string;
	    iso: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RebindPreviewRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.oldPath = source["oldPath"];
	        this.newPath = source["newPath"];
	        this.reason = source["reason"];
	        this.updatedAt = source["updatedAt"];
	        this.iso = source["iso"];
	    }
	}
	export class RebindSelection {
	    id: string;
	    oldPath: string;
	    updatedAt: string;
	    newPath: string;
	
	    static createFrom(source: any = {}) {
	        return new RebindSelection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.oldPath = source["oldPath"];
	        this.updatedAt = source["updatedAt"];
	        this.newPath = source["newPath"];
	    }
	}
	export class ResolveReviewPayload {
	    kind: string;
	    metadata?: PickedLaunchFile;
	    confidence?: number;
	
	    static createFrom(source: any = {}) {
	        return new ResolveReviewPayload(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.metadata = this.convertValues(source["metadata"], PickedLaunchFile);
	        this.confidence = source["confidence"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ResolveReviewResponse {
	    id: string;
	    status: string;
	    game?: domain.Game;
	
	    static createFrom(source: any = {}) {
	        return new ResolveReviewResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.status = source["status"];
	        this.game = this.convertValues(source["game"], domain.Game);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RestoreSaveBackupResponse {
	    backup: domain.SaveBackup;
	    preRestoreBackup: domain.SaveBackup;
	
	    static createFrom(source: any = {}) {
	        return new RestoreSaveBackupResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.backup = this.convertValues(source["backup"], domain.SaveBackup);
	        this.preRestoreBackup = this.convertValues(source["preRestoreBackup"], domain.SaveBackup);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RetrySessionSaveResult {
	    ok: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RetrySessionSaveResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	    }
	}
	export class SaveLLMTranslatorSettingsRequest {
	    enabled: boolean;
	    endpoint: string;
	    model: string;
	    apiKey?: string;
	    clearApiKey?: boolean;
	    targetLanguage?: string;
	    timeoutMs?: number;
	
	    static createFrom(source: any = {}) {
	        return new SaveLLMTranslatorSettingsRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.endpoint = source["endpoint"];
	        this.model = source["model"];
	        this.apiKey = source["apiKey"];
	        this.clearApiKey = source["clearApiKey"];
	        this.targetLanguage = source["targetLanguage"];
	        this.timeoutMs = source["timeoutMs"];
	    }
	}
	export class SoftDeleteResponse {
	    removed: domain.RecentlyRemovedEntry[];
	    skipped: storage.TrashItemOutcome[];
	    missing: storage.TrashItemOutcome[];
	    recentlyRemoved: domain.RecentlyRemovedEntry[];
	
	    static createFrom(source: any = {}) {
	        return new SoftDeleteResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.removed = this.convertValues(source["removed"], domain.RecentlyRemovedEntry);
	        this.skipped = this.convertValues(source["skipped"], storage.TrashItemOutcome);
	        this.missing = this.convertValues(source["missing"], storage.TrashItemOutcome);
	        this.recentlyRemoved = this.convertValues(source["recentlyRemoved"], domain.RecentlyRemovedEntry);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class UnarchiveGameResult {
	    game: domain.Game;
	    restoredBackup?: domain.SaveBackup;
	    preRestoreBackup?: domain.SaveBackup;
	
	    static createFrom(source: any = {}) {
	        return new UnarchiveGameResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.game = this.convertValues(source["game"], domain.Game);
	        this.restoredBackup = this.convertValues(source["restoredBackup"], domain.SaveBackup);
	        this.preRestoreBackup = this.convertValues(source["preRestoreBackup"], domain.SaveBackup);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace discover {
	
	export class FeedRequest {
	    source: string;
	    mode: string;
	    query?: string;
	    page?: number;
	
	    static createFrom(source: any = {}) {
	        return new FeedRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = source["source"];
	        this.mode = source["mode"];
	        this.query = source["query"];
	        this.page = source["page"];
	    }
	}
	export class OfficialLink {
	    label: string;
	    url: string;
	    kind?: string;
	
	    static createFrom(source: any = {}) {
	        return new OfficialLink(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.url = source["url"];
	        this.kind = source["kind"];
	    }
	}
	export class Item {
	    source: string;
	    sourceId: string;
	    title: string;
	    originalTitle?: string;
	    developer?: string;
	    releaseDate?: string;
	    coverUrl?: string;
	    description?: string;
	    rating?: number;
	    ratingCount?: number;
	    tags?: string[];
	    hasChinese?: boolean;
	    officialUrl: string;
	    officialLinks?: OfficialLink[];
	    inLibraryGameId?: string;
	
	    static createFrom(source: any = {}) {
	        return new Item(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = source["source"];
	        this.sourceId = source["sourceId"];
	        this.title = source["title"];
	        this.originalTitle = source["originalTitle"];
	        this.developer = source["developer"];
	        this.releaseDate = source["releaseDate"];
	        this.coverUrl = source["coverUrl"];
	        this.description = source["description"];
	        this.rating = source["rating"];
	        this.ratingCount = source["ratingCount"];
	        this.tags = source["tags"];
	        this.hasChinese = source["hasChinese"];
	        this.officialUrl = source["officialUrl"];
	        this.officialLinks = this.convertValues(source["officialLinks"], OfficialLink);
	        this.inLibraryGameId = source["inLibraryGameId"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FeedResult {
	    source: string;
	    mode: string;
	    query?: string;
	    page: number;
	    hasMore: boolean;
	    cached: boolean;
	    fetchedAt: string;
	    items: Item[];
	
	    static createFrom(source: any = {}) {
	        return new FeedResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = source["source"];
	        this.mode = source["mode"];
	        this.query = source["query"];
	        this.page = source["page"];
	        this.hasMore = source["hasMore"];
	        this.cached = source["cached"];
	        this.fetchedAt = source["fetchedAt"];
	        this.items = this.convertValues(source["items"], Item);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	

}

export namespace domain {
	
	export class AddManualSessionRequest {
	    gameId: string;
	    date: string;
	    durationMinutes: number;
	    note?: string;
	
	    static createFrom(source: any = {}) {
	        return new AddManualSessionRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.gameId = source["gameId"];
	        this.date = source["date"];
	        this.durationMinutes = source["durationMinutes"];
	        this.note = source["note"];
	    }
	}
	export class Bookshelf {
	    id: string;
	    name: string;
	    createdAt: string;
	
	    static createFrom(source: any = {}) {
	        return new Bookshelf(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.createdAt = source["createdAt"];
	    }
	}
	export class LocaleEmulatorConfig {
	    enabled: boolean;
	    executablePath: string;
	
	    static createFrom(source: any = {}) {
	        return new LocaleEmulatorConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.executablePath = source["executablePath"];
	    }
	}
	export class MetadataCandidate {
	    source: string;
	    providerId?: string;
	    sourceId: string;
	    confidence: number;
	    matchedQuery?: string;
	    title: string;
	    originalTitle: string;
	    developer: string;
	    releaseDate: string;
	    descriptionPreview: string;
	    coverUrl: string;
	
	    static createFrom(source: any = {}) {
	        return new MetadataCandidate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = source["source"];
	        this.providerId = source["providerId"];
	        this.sourceId = source["sourceId"];
	        this.confidence = source["confidence"];
	        this.matchedQuery = source["matchedQuery"];
	        this.title = source["title"];
	        this.originalTitle = source["originalTitle"];
	        this.developer = source["developer"];
	        this.releaseDate = source["releaseDate"];
	        this.descriptionPreview = source["descriptionPreview"];
	        this.coverUrl = source["coverUrl"];
	    }
	}
	export class LocalizedTitles {
	    zh?: string;
	    ja?: string;
	    en?: string;
	
	    static createFrom(source: any = {}) {
	        return new LocalizedTitles(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.zh = source["zh"];
	        this.ja = source["ja"];
	        this.en = source["en"];
	    }
	}
	export class TitleAlias {
	    title: string;
	    language?: string;
	
	    static createFrom(source: any = {}) {
	        return new TitleAlias(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.language = source["language"];
	    }
	}
	export class GamePatch {
	    mode?: string;
	    title?: string;
	    originalTitle?: string;
	    titleAliases?: TitleAlias[];
	    localizedTitles?: LocalizedTitles;
	    preferProviderName?: boolean;
	    description?: string;
	    descriptionOriginal?: string;
	    descriptionZh?: string;
	    translationStatus?: string;
	    translationUpdatedAt?: string;
	    descriptionSourceHash?: string;
	    metadataSource?: string;
	    metadataSourceId?: string;
	    metadataConfidence?: number;
	    metadataReviewCandidates?: MetadataCandidate[];
	    metadataReviewQueuedAt?: string;
	    metadataManualFields?: string[];
	    developer?: string;
	    releaseDate?: string;
	    installPath?: string;
	    executablePath?: string;
	    launchArguments?: string;
	    alternateLaunchPaths?: string[];
	    launchIconDataUrl?: string;
	    launchFileType?: string;
	    launchTargetPath?: string;
	    launchTargetArguments?: string;
	    launchTargetWorkingDirectory?: string;
	    isoPath?: string;
	    isoInternalPath?: string;
	    isoVolumeIndex?: number;
	    isoVolumeLabel?: string;
	    isoVolumeFileSystem?: string;
	    isoPurpose?: string;
	    runAsAdministrator?: boolean;
	    savePaths?: string[];
	    localeEmulator?: LocaleEmulatorConfig;
	    magpieEnabled?: boolean;
	    magpiePresetId?: string;
	    workingDirectory?: string;
	    coverPath?: string;
	    backgroundPath?: string;
	    heroFit?: string;
	    heroFocalX?: number;
	    heroFocalY?: number;
	    status?: string;
	    archived?: boolean;
	    archivedInstallPath?: string;
	    archivedAt?: string;
	    nsfw?: boolean;
	    clearNsfw?: boolean;
	    tags?: string[];
	    rating?: number;
	    ratingNote?: string;
	    bgmScore?: number;
	    bgmScoreCount?: number;
	    bgmRank?: number;
	    bgmId?: number;
	    bgmRatingStatus?: string;
	    bgmRatingCheckedAt?: string;
	    bgmRatingLastAttemptAt?: string;
	    bgmRatingNextRetryAt?: string;
	    steamAppId?: number;
	    steamPlaySeconds?: number;
	    steamSyncedAt?: string;
	    bookshelfIds?: string[];
	    updatedAt?: string;
	
	    static createFrom(source: any = {}) {
	        return new GamePatch(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.mode = source["mode"];
	        this.title = source["title"];
	        this.originalTitle = source["originalTitle"];
	        this.titleAliases = this.convertValues(source["titleAliases"], TitleAlias);
	        this.localizedTitles = this.convertValues(source["localizedTitles"], LocalizedTitles);
	        this.preferProviderName = source["preferProviderName"];
	        this.description = source["description"];
	        this.descriptionOriginal = source["descriptionOriginal"];
	        this.descriptionZh = source["descriptionZh"];
	        this.translationStatus = source["translationStatus"];
	        this.translationUpdatedAt = source["translationUpdatedAt"];
	        this.descriptionSourceHash = source["descriptionSourceHash"];
	        this.metadataSource = source["metadataSource"];
	        this.metadataSourceId = source["metadataSourceId"];
	        this.metadataConfidence = source["metadataConfidence"];
	        this.metadataReviewCandidates = this.convertValues(source["metadataReviewCandidates"], MetadataCandidate);
	        this.metadataReviewQueuedAt = source["metadataReviewQueuedAt"];
	        this.metadataManualFields = source["metadataManualFields"];
	        this.developer = source["developer"];
	        this.releaseDate = source["releaseDate"];
	        this.installPath = source["installPath"];
	        this.executablePath = source["executablePath"];
	        this.launchArguments = source["launchArguments"];
	        this.alternateLaunchPaths = source["alternateLaunchPaths"];
	        this.launchIconDataUrl = source["launchIconDataUrl"];
	        this.launchFileType = source["launchFileType"];
	        this.launchTargetPath = source["launchTargetPath"];
	        this.launchTargetArguments = source["launchTargetArguments"];
	        this.launchTargetWorkingDirectory = source["launchTargetWorkingDirectory"];
	        this.isoPath = source["isoPath"];
	        this.isoInternalPath = source["isoInternalPath"];
	        this.isoVolumeIndex = source["isoVolumeIndex"];
	        this.isoVolumeLabel = source["isoVolumeLabel"];
	        this.isoVolumeFileSystem = source["isoVolumeFileSystem"];
	        this.isoPurpose = source["isoPurpose"];
	        this.runAsAdministrator = source["runAsAdministrator"];
	        this.savePaths = source["savePaths"];
	        this.localeEmulator = this.convertValues(source["localeEmulator"], LocaleEmulatorConfig);
	        this.magpieEnabled = source["magpieEnabled"];
	        this.magpiePresetId = source["magpiePresetId"];
	        this.workingDirectory = source["workingDirectory"];
	        this.coverPath = source["coverPath"];
	        this.backgroundPath = source["backgroundPath"];
	        this.heroFit = source["heroFit"];
	        this.heroFocalX = source["heroFocalX"];
	        this.heroFocalY = source["heroFocalY"];
	        this.status = source["status"];
	        this.archived = source["archived"];
	        this.archivedInstallPath = source["archivedInstallPath"];
	        this.archivedAt = source["archivedAt"];
	        this.nsfw = source["nsfw"];
	        this.clearNsfw = source["clearNsfw"];
	        this.tags = source["tags"];
	        this.rating = source["rating"];
	        this.ratingNote = source["ratingNote"];
	        this.bgmScore = source["bgmScore"];
	        this.bgmScoreCount = source["bgmScoreCount"];
	        this.bgmRank = source["bgmRank"];
	        this.bgmId = source["bgmId"];
	        this.bgmRatingStatus = source["bgmRatingStatus"];
	        this.bgmRatingCheckedAt = source["bgmRatingCheckedAt"];
	        this.bgmRatingLastAttemptAt = source["bgmRatingLastAttemptAt"];
	        this.bgmRatingNextRetryAt = source["bgmRatingNextRetryAt"];
	        this.steamAppId = source["steamAppId"];
	        this.steamPlaySeconds = source["steamPlaySeconds"];
	        this.steamSyncedAt = source["steamSyncedAt"];
	        this.bookshelfIds = source["bookshelfIds"];
	        this.updatedAt = source["updatedAt"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class BulkMetadataEnrichmentResult {
	    kind: string;
	    metadata?: GamePatch;
	    candidates?: MetadataCandidate[];
	    confidence?: number;
	
	    static createFrom(source: any = {}) {
	        return new BulkMetadataEnrichmentResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.metadata = this.convertValues(source["metadata"], GamePatch);
	        this.candidates = this.convertValues(source["candidates"], MetadataCandidate);
	        this.confidence = source["confidence"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CacheSkipReason {
	    path: string;
	    reason: string;
	    details?: string;
	
	    static createFrom(source: any = {}) {
	        return new CacheSkipReason(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.reason = source["reason"];
	        this.details = source["details"];
	    }
	}
	export class CacheCleanupResult {
	    limitBytes: number;
	    beforeBytes: number;
	    afterBytes: number;
	    deleted: string[];
	    skipped: string[];
	    skipReasons?: CacheSkipReason[];
	
	    static createFrom(source: any = {}) {
	        return new CacheCleanupResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.limitBytes = source["limitBytes"];
	        this.beforeBytes = source["beforeBytes"];
	        this.afterBytes = source["afterBytes"];
	        this.deleted = source["deleted"];
	        this.skipped = source["skipped"];
	        this.skipReasons = this.convertValues(source["skipReasons"], CacheSkipReason);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CacheDirectoryStats {
	    name: string;
	    path: string;
	    fileCount: number;
	    bytes: number;
	
	    static createFrom(source: any = {}) {
	        return new CacheDirectoryStats(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.fileCount = source["fileCount"];
	        this.bytes = source["bytes"];
	    }
	}
	
	export class ProtectedStorageStats {
	    fileCount: number;
	    bytes: number;
	
	    static createFrom(source: any = {}) {
	        return new ProtectedStorageStats(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fileCount = source["fileCount"];
	        this.bytes = source["bytes"];
	    }
	}
	export class CacheStats {
	    root: string;
	    directories: CacheDirectoryStats[];
	    totalFiles: number;
	    totalBytes: number;
	    limitBytes?: number;
	    protectedStorage?: ProtectedStorageStats;
	
	    static createFrom(source: any = {}) {
	        return new CacheStats(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.root = source["root"];
	        this.directories = this.convertValues(source["directories"], CacheDirectoryStats);
	        this.totalFiles = source["totalFiles"];
	        this.totalBytes = source["totalBytes"];
	        this.limitBytes = source["limitBytes"];
	        this.protectedStorage = this.convertValues(source["protectedStorage"], ProtectedStorageStats);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SaveBackupSource {
	    path: string;
	    portablePath?: string;
	    snapshot: string;
	    isFile?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SaveBackupSource(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.portablePath = source["portablePath"];
	        this.snapshot = source["snapshot"];
	        this.isFile = source["isFile"];
	    }
	}
	export class SaveBackup {
	    id: string;
	    createdAt: string;
	    reason: string;
	    pinned?: boolean;
	    note?: string;
	    sources: SaveBackupSource[];
	    directory: string;
	
	    static createFrom(source: any = {}) {
	        return new SaveBackup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.createdAt = source["createdAt"];
	        this.reason = source["reason"];
	        this.pinned = source["pinned"];
	        this.note = source["note"];
	        this.sources = this.convertValues(source["sources"], SaveBackupSource);
	        this.directory = source["directory"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CloudSyncResult {
	    ok: boolean;
	    direction: string;
	    uploaded: number;
	    downloaded: number;
	    skipped: number;
	    message?: string;
	    backups?: SaveBackup[];
	
	    static createFrom(source: any = {}) {
	        return new CloudSyncResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.direction = source["direction"];
	        this.uploaded = source["uploaded"];
	        this.downloaded = source["downloaded"];
	        this.skipped = source["skipped"];
	        this.message = source["message"];
	        this.backups = this.convertValues(source["backups"], SaveBackup);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CloudSyncSettings {
	    enabled: boolean;
	    provider: string;
	    localFolderPath?: string;
	    webdavUrl?: string;
	    webdavUsername?: string;
	    hasPassword: boolean;
	    autoBackupOnExit: boolean;
	    maxBackupsPerGame: number;
	    autoSyncAfterBackup?: boolean;
	    updatedAt?: string;
	
	    static createFrom(source: any = {}) {
	        return new CloudSyncSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.provider = source["provider"];
	        this.localFolderPath = source["localFolderPath"];
	        this.webdavUrl = source["webdavUrl"];
	        this.webdavUsername = source["webdavUsername"];
	        this.hasPassword = source["hasPassword"];
	        this.autoBackupOnExit = source["autoBackupOnExit"];
	        this.maxBackupsPerGame = source["maxBackupsPerGame"];
	        this.autoSyncAfterBackup = source["autoSyncAfterBackup"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class CloudSyncTestResult {
	    ok: boolean;
	    provider: string;
	    message: string;
	    remoteFileCount?: number;
	
	    static createFrom(source: any = {}) {
	        return new CloudSyncTestResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.provider = source["provider"];
	        this.message = source["message"];
	        this.remoteFileCount = source["remoteFileCount"];
	    }
	}
	export class CollectionPreference {
	    sort: string;
	    direction: string;
	    gameOrderIds: string[];
	
	    static createFrom(source: any = {}) {
	        return new CollectionPreference(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sort = source["sort"];
	        this.direction = source["direction"];
	        this.gameOrderIds = source["gameOrderIds"];
	    }
	}
	export class CoverCandidate {
	    id: string;
	    providerId?: string;
	    title: string;
	    source: string;
	    path: string;
	    width: number;
	    height: number;
	    score: number;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new CoverCandidate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.providerId = source["providerId"];
	        this.title = source["title"];
	        this.source = source["source"];
	        this.path = source["path"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.score = source["score"];
	        this.reason = source["reason"];
	    }
	}
	export class EnhancementToolStatus {
	    id: string;
	    name: string;
	    version: string;
	    sourceUrl: string;
	    license: string;
	    executable: string;
	    status: string;
	    executablePath?: string;
	    reused: boolean;
	    error?: string;
	    errorCode?: string;
	    configuredPath?: string;
	
	    static createFrom(source: any = {}) {
	        return new EnhancementToolStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.version = source["version"];
	        this.sourceUrl = source["sourceUrl"];
	        this.license = source["license"];
	        this.executable = source["executable"];
	        this.status = source["status"];
	        this.executablePath = source["executablePath"];
	        this.reused = source["reused"];
	        this.error = source["error"];
	        this.errorCode = source["errorCode"];
	        this.configuredPath = source["configuredPath"];
	    }
	}
	export class PlaySession {
	    sessionId: string;
	    startedAt: string;
	    endedAt: string;
	    durationSeconds: number;
	    note?: string;
	
	    static createFrom(source: any = {}) {
	        return new PlaySession(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.startedAt = source["startedAt"];
	        this.endedAt = source["endedAt"];
	        this.durationSeconds = source["durationSeconds"];
	        this.note = source["note"];
	    }
	}
	export class Game {
	    id: string;
	    title: string;
	    originalTitle: string;
	    titleAliases?: TitleAlias[];
	    localizedTitles?: LocalizedTitles;
	    preferProviderName?: boolean;
	    description: string;
	    descriptionOriginal?: string;
	    descriptionZh?: string;
	    translationStatus?: string;
	    translationUpdatedAt?: string;
	    descriptionSourceHash?: string;
	    metadataSource?: string;
	    metadataSourceId?: string;
	    metadataConfidence?: number;
	    metadataReviewCandidates?: MetadataCandidate[];
	    metadataReviewQueuedAt?: string;
	    metadataManualFields?: string[];
	    developer: string;
	    releaseDate: string;
	    installPath: string;
	    executablePath: string;
	    launchArguments?: string;
	    alternateLaunchPaths?: string[];
	    launchIconDataUrl?: string;
	    launchFileType?: string;
	    launchTargetPath?: string;
	    launchTargetArguments?: string;
	    launchTargetWorkingDirectory?: string;
	    isoPath?: string;
	    isoInternalPath?: string;
	    isoVolumeIndex?: number;
	    isoVolumeLabel?: string;
	    isoVolumeFileSystem?: string;
	    isoPurpose?: string;
	    runAsAdministrator?: boolean;
	    savePaths?: string[];
	    localeEmulator?: LocaleEmulatorConfig;
	    magpieEnabled?: boolean;
	    magpiePresetId?: string;
	    workingDirectory: string;
	    coverPath: string;
	    backgroundPath: string;
	    heroFit?: string;
	    heroFocalX?: number;
	    heroFocalY?: number;
	    status: string;
	    archived?: boolean;
	    archivedInstallPath?: string;
	    archivedAt?: string;
	    nsfw?: boolean;
	    tags: string[];
	    rating: number;
	    ratingNote?: string;
	    bgmScore?: number;
	    bgmScoreCount?: number;
	    bgmRank?: number;
	    bgmId?: number;
	    bgmRatingStatus?: string;
	    bgmRatingCheckedAt?: string;
	    bgmRatingLastAttemptAt?: string;
	    bgmRatingNextRetryAt?: string;
	    playCount: number;
	    totalPlaySeconds: number;
	    steamAppId?: number;
	    steamPlaySeconds?: number;
	    steamSyncedAt?: string;
	    playTimeAdjustmentSeconds?: number;
	    playTimeAdjustmentUpdatedAt?: string;
	    currentSessionId?: string;
	    currentSessionStartedAt?: string;
	    currentSessionObservedSeconds?: number;
	    currentSessionObservedAt?: string;
	    currentSessionMonitoringState?: string;
	    lastPlayedAt?: string;
	    createdAt: string;
	    updatedAt: string;
	    sessions?: PlaySession[];
	    bookshelfIds?: string[];
	
	    static createFrom(source: any = {}) {
	        return new Game(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.originalTitle = source["originalTitle"];
	        this.titleAliases = this.convertValues(source["titleAliases"], TitleAlias);
	        this.localizedTitles = this.convertValues(source["localizedTitles"], LocalizedTitles);
	        this.preferProviderName = source["preferProviderName"];
	        this.description = source["description"];
	        this.descriptionOriginal = source["descriptionOriginal"];
	        this.descriptionZh = source["descriptionZh"];
	        this.translationStatus = source["translationStatus"];
	        this.translationUpdatedAt = source["translationUpdatedAt"];
	        this.descriptionSourceHash = source["descriptionSourceHash"];
	        this.metadataSource = source["metadataSource"];
	        this.metadataSourceId = source["metadataSourceId"];
	        this.metadataConfidence = source["metadataConfidence"];
	        this.metadataReviewCandidates = this.convertValues(source["metadataReviewCandidates"], MetadataCandidate);
	        this.metadataReviewQueuedAt = source["metadataReviewQueuedAt"];
	        this.metadataManualFields = source["metadataManualFields"];
	        this.developer = source["developer"];
	        this.releaseDate = source["releaseDate"];
	        this.installPath = source["installPath"];
	        this.executablePath = source["executablePath"];
	        this.launchArguments = source["launchArguments"];
	        this.alternateLaunchPaths = source["alternateLaunchPaths"];
	        this.launchIconDataUrl = source["launchIconDataUrl"];
	        this.launchFileType = source["launchFileType"];
	        this.launchTargetPath = source["launchTargetPath"];
	        this.launchTargetArguments = source["launchTargetArguments"];
	        this.launchTargetWorkingDirectory = source["launchTargetWorkingDirectory"];
	        this.isoPath = source["isoPath"];
	        this.isoInternalPath = source["isoInternalPath"];
	        this.isoVolumeIndex = source["isoVolumeIndex"];
	        this.isoVolumeLabel = source["isoVolumeLabel"];
	        this.isoVolumeFileSystem = source["isoVolumeFileSystem"];
	        this.isoPurpose = source["isoPurpose"];
	        this.runAsAdministrator = source["runAsAdministrator"];
	        this.savePaths = source["savePaths"];
	        this.localeEmulator = this.convertValues(source["localeEmulator"], LocaleEmulatorConfig);
	        this.magpieEnabled = source["magpieEnabled"];
	        this.magpiePresetId = source["magpiePresetId"];
	        this.workingDirectory = source["workingDirectory"];
	        this.coverPath = source["coverPath"];
	        this.backgroundPath = source["backgroundPath"];
	        this.heroFit = source["heroFit"];
	        this.heroFocalX = source["heroFocalX"];
	        this.heroFocalY = source["heroFocalY"];
	        this.status = source["status"];
	        this.archived = source["archived"];
	        this.archivedInstallPath = source["archivedInstallPath"];
	        this.archivedAt = source["archivedAt"];
	        this.nsfw = source["nsfw"];
	        this.tags = source["tags"];
	        this.rating = source["rating"];
	        this.ratingNote = source["ratingNote"];
	        this.bgmScore = source["bgmScore"];
	        this.bgmScoreCount = source["bgmScoreCount"];
	        this.bgmRank = source["bgmRank"];
	        this.bgmId = source["bgmId"];
	        this.bgmRatingStatus = source["bgmRatingStatus"];
	        this.bgmRatingCheckedAt = source["bgmRatingCheckedAt"];
	        this.bgmRatingLastAttemptAt = source["bgmRatingLastAttemptAt"];
	        this.bgmRatingNextRetryAt = source["bgmRatingNextRetryAt"];
	        this.playCount = source["playCount"];
	        this.totalPlaySeconds = source["totalPlaySeconds"];
	        this.steamAppId = source["steamAppId"];
	        this.steamPlaySeconds = source["steamPlaySeconds"];
	        this.steamSyncedAt = source["steamSyncedAt"];
	        this.playTimeAdjustmentSeconds = source["playTimeAdjustmentSeconds"];
	        this.playTimeAdjustmentUpdatedAt = source["playTimeAdjustmentUpdatedAt"];
	        this.currentSessionId = source["currentSessionId"];
	        this.currentSessionStartedAt = source["currentSessionStartedAt"];
	        this.currentSessionObservedSeconds = source["currentSessionObservedSeconds"];
	        this.currentSessionObservedAt = source["currentSessionObservedAt"];
	        this.currentSessionMonitoringState = source["currentSessionMonitoringState"];
	        this.lastPlayedAt = source["lastPlayedAt"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.sessions = this.convertValues(source["sessions"], PlaySession);
	        this.bookshelfIds = source["bookshelfIds"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class GatewayHealthStatus {
	    ok: boolean;
	    url: string;
	    version?: string;
	    latencyMs: number;
	    capabilities?: Record<string, boolean>;
	    cachedEntries?: number;
	    cachedAssets?: number;
	    message?: string;
	
	    static createFrom(source: any = {}) {
	        return new GatewayHealthStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.url = source["url"];
	        this.version = source["version"];
	        this.latencyMs = source["latencyMs"];
	        this.capabilities = source["capabilities"];
	        this.cachedEntries = source["cachedEntries"];
	        this.cachedAssets = source["cachedAssets"];
	        this.message = source["message"];
	    }
	}
	export class HeatmapDayGame {
	    gameId: string;
	    title: string;
	    seconds: number;
	    sessions?: number;
	
	    static createFrom(source: any = {}) {
	        return new HeatmapDayGame(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.gameId = source["gameId"];
	        this.title = source["title"];
	        this.seconds = source["seconds"];
	        this.sessions = source["sessions"];
	    }
	}
	export class ISOEntry {
	    volumeIndex: number;
	    name: string;
	    relativePath: string;
	    isDirectory: boolean;
	    extension: string;
	
	    static createFrom(source: any = {}) {
	        return new ISOEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.volumeIndex = source["volumeIndex"];
	        this.name = source["name"];
	        this.relativePath = source["relativePath"];
	        this.isDirectory = source["isDirectory"];
	        this.extension = source["extension"];
	    }
	}
	export class ISOVolume {
	    index: number;
	    driveLetter?: string;
	    label: string;
	    fileSystem: string;
	    rootPath?: string;
	
	    static createFrom(source: any = {}) {
	        return new ISOVolume(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.driveLetter = source["driveLetter"];
	        this.label = source["label"];
	        this.fileSystem = source["fileSystem"];
	        this.rootPath = source["rootPath"];
	    }
	}
	export class ISOMountResult {
	    leaseId: string;
	    imagePath: string;
	    mountedByUs: boolean;
	    volumes: ISOVolume[];
	    entries: ISOEntry[];
	    listingTruncated: boolean;
	    warnings: string[];
	    purpose: string;
	    shouldRecordPlayTime: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ISOMountResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.leaseId = source["leaseId"];
	        this.imagePath = source["imagePath"];
	        this.mountedByUs = source["mountedByUs"];
	        this.volumes = this.convertValues(source["volumes"], ISOVolume);
	        this.entries = this.convertValues(source["entries"], ISOEntry);
	        this.listingTruncated = source["listingTruncated"];
	        this.warnings = source["warnings"];
	        this.purpose = source["purpose"];
	        this.shouldRecordPlayTime = source["shouldRecordPlayTime"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ISOReleaseResult {
	    released: boolean;
	    retryScheduled?: boolean;
	    blocked?: boolean;
	    reason?: string;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new ISOReleaseResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.released = source["released"];
	        this.retryScheduled = source["retryScheduled"];
	        this.blocked = source["blocked"];
	        this.reason = source["reason"];
	        this.error = source["error"];
	    }
	}
	
	export class IntegrationSettings {
	    magpieEnabled?: boolean;
	    magpiePath?: string;
	    localeEmulatorPath?: string;
	
	    static createFrom(source: any = {}) {
	        return new IntegrationSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.magpieEnabled = source["magpieEnabled"];
	        this.magpiePath = source["magpiePath"];
	        this.localeEmulatorPath = source["localeEmulatorPath"];
	    }
	}
	export class LaunchCandidate {
	    title: string;
	    originalTitle?: string;
	    executablePath: string;
	    installPath: string;
	    workingDirectory: string;
	    relativePath: string;
	    recommended: boolean;
	    needsReview: boolean;
	    selectionReason?: string;
	    launchIconDataUrl?: string;
	    launchFileType?: string;
	    launchTargetPath?: string;
	    launchTargetArguments?: string;
	    launchTargetWorkingDirectory?: string;
	
	    static createFrom(source: any = {}) {
	        return new LaunchCandidate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.originalTitle = source["originalTitle"];
	        this.executablePath = source["executablePath"];
	        this.installPath = source["installPath"];
	        this.workingDirectory = source["workingDirectory"];
	        this.relativePath = source["relativePath"];
	        this.recommended = source["recommended"];
	        this.needsReview = source["needsReview"];
	        this.selectionReason = source["selectionReason"];
	        this.launchIconDataUrl = source["launchIconDataUrl"];
	        this.launchFileType = source["launchFileType"];
	        this.launchTargetPath = source["launchTargetPath"];
	        this.launchTargetArguments = source["launchTargetArguments"];
	        this.launchTargetWorkingDirectory = source["launchTargetWorkingDirectory"];
	    }
	}
	export class LaunchIconMetadata {
	    fileName: string;
	    exists: boolean;
	    fileSize?: number;
	    modifiedAt?: number;
	    shortcutError?: string;
	    iconDataUrl: string;
	    iconSource: string;
	    iconFallback: boolean;
	    fileType: string;
	    targetPath?: string;
	    targetArguments?: string;
	    targetWorkingDirectory?: string;
	
	    static createFrom(source: any = {}) {
	        return new LaunchIconMetadata(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fileName = source["fileName"];
	        this.exists = source["exists"];
	        this.fileSize = source["fileSize"];
	        this.modifiedAt = source["modifiedAt"];
	        this.shortcutError = source["shortcutError"];
	        this.iconDataUrl = source["iconDataUrl"];
	        this.iconSource = source["iconSource"];
	        this.iconFallback = source["iconFallback"];
	        this.fileType = source["fileType"];
	        this.targetPath = source["targetPath"];
	        this.targetArguments = source["targetArguments"];
	        this.targetWorkingDirectory = source["targetWorkingDirectory"];
	    }
	}
	export class LaunchResult {
	    launched: boolean;
	    reason?: string;
	    isoDrivePath?: string;
	    recovery?: string;
	    suggestedWorkingDirectory?: string;
	    details?: string;
	    sessionId?: string;
	    startedAt?: string;
	    tracked?: boolean;
	    integrationWarning?: string;
	
	    static createFrom(source: any = {}) {
	        return new LaunchResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.launched = source["launched"];
	        this.reason = source["reason"];
	        this.isoDrivePath = source["isoDrivePath"];
	        this.recovery = source["recovery"];
	        this.suggestedWorkingDirectory = source["suggestedWorkingDirectory"];
	        this.details = source["details"];
	        this.sessionId = source["sessionId"];
	        this.startedAt = source["startedAt"];
	        this.tracked = source["tracked"];
	        this.integrationWarning = source["integrationWarning"];
	    }
	}
	export class LaunchScanIssue {
	    path: string;
	    code: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new LaunchScanIssue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.code = source["code"];
	        this.reason = source["reason"];
	    }
	}
	export class LaunchScanOptions {
	    maxDepth?: number;
	    maxFiles?: number;
	    maxGameFolders?: number;
	    maxDurationMs?: number;
	
	    static createFrom(source: any = {}) {
	        return new LaunchScanOptions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.maxDepth = source["maxDepth"];
	        this.maxFiles = source["maxFiles"];
	        this.maxGameFolders = source["maxGameFolders"];
	        this.maxDurationMs = source["maxDurationMs"];
	    }
	}
	export class LaunchScanItem {
	    path: string;
	    relativePath: string;
	    scanRootPath?: string;
	    scanOptions?: LaunchScanOptions;
	    isInput?: boolean;
	    status: string;
	    candidatePaths: string[];
	    selectedLaunchPaths?: string[];
	    isoPaths: string[];
	    issues: LaunchScanIssue[];
	
	    static createFrom(source: any = {}) {
	        return new LaunchScanItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.relativePath = source["relativePath"];
	        this.scanRootPath = source["scanRootPath"];
	        this.scanOptions = this.convertValues(source["scanOptions"], LaunchScanOptions);
	        this.isInput = source["isInput"];
	        this.status = source["status"];
	        this.candidatePaths = source["candidatePaths"];
	        this.selectedLaunchPaths = source["selectedLaunchPaths"];
	        this.isoPaths = source["isoPaths"];
	        this.issues = this.convertValues(source["issues"], LaunchScanIssue);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class LaunchScanResult {
	    rootPaths?: string[];
	    rootPath: string;
	    gameFolderCount?: number;
	    scannedFiles: number;
	    skippedLinks: number;
	    skippedDirectories: number;
	    limitReached: boolean;
	    timeLimitReached?: boolean;
	    cancelled?: boolean;
	    needsReviewCount?: number;
	    candidates: LaunchCandidate[];
	    items: LaunchScanItem[];
	
	    static createFrom(source: any = {}) {
	        return new LaunchScanResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.rootPaths = source["rootPaths"];
	        this.rootPath = source["rootPath"];
	        this.gameFolderCount = source["gameFolderCount"];
	        this.scannedFiles = source["scannedFiles"];
	        this.skippedLinks = source["skippedLinks"];
	        this.skippedDirectories = source["skippedDirectories"];
	        this.limitReached = source["limitReached"];
	        this.timeLimitReached = source["timeLimitReached"];
	        this.cancelled = source["cancelled"];
	        this.needsReviewCount = source["needsReviewCount"];
	        this.candidates = this.convertValues(source["candidates"], LaunchCandidate);
	        this.items = this.convertValues(source["items"], LaunchScanItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class UpdateSettings {
	    autoCheck?: boolean;
	    ignoredVersion?: string;
	    customMirrorBase?: string;
	
	    static createFrom(source: any = {}) {
	        return new UpdateSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.autoCheck = source["autoCheck"];
	        this.ignoredVersion = source["ignoredVersion"];
	        this.customMirrorBase = source["customMirrorBase"];
	    }
	}
	export class ProviderSettings {
	    disabled: string[];
	    priority: Record<string, number>;
	    capabilityOff: Record<string, Array<string>>;
	    steamGridDBApiKey?: string;
	    igdbClientId?: string;
	    igdbClientSecret?: string;
	    braveSearchApiKey?: string;
	    googleCseApiKey?: string;
	    googleCseCx?: string;
	    coverGatewayUrl?: string;
	    coverGatewayToken?: string;
	
	    static createFrom(source: any = {}) {
	        return new ProviderSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.disabled = source["disabled"];
	        this.priority = source["priority"];
	        this.capabilityOff = source["capabilityOff"];
	        this.steamGridDBApiKey = source["steamGridDBApiKey"];
	        this.igdbClientId = source["igdbClientId"];
	        this.igdbClientSecret = source["igdbClientSecret"];
	        this.braveSearchApiKey = source["braveSearchApiKey"];
	        this.googleCseApiKey = source["googleCseApiKey"];
	        this.googleCseCx = source["googleCseCx"];
	        this.coverGatewayUrl = source["coverGatewayUrl"];
	        this.coverGatewayToken = source["coverGatewayToken"];
	    }
	}
	export class PrivacySettings {
	    nsfwMode?: string;
	    hoverReveal: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PrivacySettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.nsfwMode = source["nsfwMode"];
	        this.hoverReveal = source["hoverReveal"];
	    }
	}
	export class MachinePreferences {
	    themeId?: string;
	    displayLanguage?: string;
	    startFullscreen: boolean;
	    collectionScope?: string;
	    collectionBookshelfId?: string;
	    privacy?: PrivacySettings;
	    metadataProviders: ProviderSettings;
	    integrationSettings?: IntegrationSettings;
	    update?: UpdateSettings;
	
	    static createFrom(source: any = {}) {
	        return new MachinePreferences(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.themeId = source["themeId"];
	        this.displayLanguage = source["displayLanguage"];
	        this.startFullscreen = source["startFullscreen"];
	        this.collectionScope = source["collectionScope"];
	        this.collectionBookshelfId = source["collectionBookshelfId"];
	        this.privacy = this.convertValues(source["privacy"], PrivacySettings);
	        this.metadataProviders = this.convertValues(source["metadataProviders"], ProviderSettings);
	        this.integrationSettings = this.convertValues(source["integrationSettings"], IntegrationSettings);
	        this.update = this.convertValues(source["update"], UpdateSettings);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MagpiePresetOption {
	    id: string;
	    label: string;
	    target: string;
	    description: string;
	    recommendation: string;
	
	    static createFrom(source: any = {}) {
	        return new MagpiePresetOption(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.target = source["target"];
	        this.description = source["description"];
	        this.recommendation = source["recommendation"];
	    }
	}
	
	export class MetadataQueueError {
	    message: string;
	    code?: string;
	
	    static createFrom(source: any = {}) {
	        return new MetadataQueueError(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.message = source["message"];
	        this.code = source["code"];
	    }
	}
	export class MetadataQueueSummary {
	    total: number;
	    processed: number;
	    autoCompleted: number;
	    review: number;
	    unmatched: number;
	    failed: number;
	    remaining: number;
	    pending: number;
	    processing: number;
	    cancelled?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MetadataQueueSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.total = source["total"];
	        this.processed = source["processed"];
	        this.autoCompleted = source["autoCompleted"];
	        this.review = source["review"];
	        this.unmatched = source["unmatched"];
	        this.failed = source["failed"];
	        this.remaining = source["remaining"];
	        this.pending = source["pending"];
	        this.processing = source["processing"];
	        this.cancelled = source["cancelled"];
	    }
	}
	export class MetadataQueueTask {
	    id: string;
	    gameId: string;
	    status: string;
	    result?: BulkMetadataEnrichmentResult;
	    error?: MetadataQueueError;
	    createdAt?: string;
	    updatedAt?: string;
	    recoveredAt?: string;
	
	    static createFrom(source: any = {}) {
	        return new MetadataQueueTask(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.gameId = source["gameId"];
	        this.status = source["status"];
	        this.result = this.convertValues(source["result"], BulkMetadataEnrichmentResult);
	        this.error = this.convertValues(source["error"], MetadataQueueError);
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.recoveredAt = source["recoveredAt"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class PlayStatsHeatmapDay {
	    date: string;
	    count: number;
	    level: number;
	    seconds: number;
	    sessions: number;
	    games?: HeatmapDayGame[];
	
	    static createFrom(source: any = {}) {
	        return new PlayStatsHeatmapDay(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.date = source["date"];
	        this.count = source["count"];
	        this.level = source["level"];
	        this.seconds = source["seconds"];
	        this.sessions = source["sessions"];
	        this.games = this.convertValues(source["games"], HeatmapDayGame);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PlayStatsTopItem {
	    id?: string;
	    name: string;
	    seconds: number;
	    sessionCount?: number;
	    gameCount?: number;
	    coverPath?: string;
	
	    static createFrom(source: any = {}) {
	        return new PlayStatsTopItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.seconds = source["seconds"];
	        this.sessionCount = source["sessionCount"];
	        this.gameCount = source["gameCount"];
	        this.coverPath = source["coverPath"];
	    }
	}
	export class PlayStatsSummary {
	    year: number;
	    availableYears: number[];
	    totalSeconds: number;
	    totalRecordedSeconds: number;
	    totalSessions: number;
	    averageSessionSeconds: number;
	    peakHour: number;
	    activeDays: number;
	    longestStreakDays: number;
	    heatmap: PlayStatsHeatmapDay[];
	    monthlySeconds: number[];
	    monthlySessions: number[];
	    hourlySeconds: number[];
	    hourlySessions: number[];
	    statusCounts: Record<string, number>;
	    topGames: PlayStatsTopItem[];
	    topDevelopers: PlayStatsTopItem[];
	    topTags: PlayStatsTopItem[];
	
	    static createFrom(source: any = {}) {
	        return new PlayStatsSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.year = source["year"];
	        this.availableYears = source["availableYears"];
	        this.totalSeconds = source["totalSeconds"];
	        this.totalRecordedSeconds = source["totalRecordedSeconds"];
	        this.totalSessions = source["totalSessions"];
	        this.averageSessionSeconds = source["averageSessionSeconds"];
	        this.peakHour = source["peakHour"];
	        this.activeDays = source["activeDays"];
	        this.longestStreakDays = source["longestStreakDays"];
	        this.heatmap = this.convertValues(source["heatmap"], PlayStatsHeatmapDay);
	        this.monthlySeconds = source["monthlySeconds"];
	        this.monthlySessions = source["monthlySessions"];
	        this.hourlySeconds = source["hourlySeconds"];
	        this.hourlySessions = source["hourlySessions"];
	        this.statusCounts = source["statusCounts"];
	        this.topGames = this.convertValues(source["topGames"], PlayStatsTopItem);
	        this.topDevelopers = this.convertValues(source["topDevelopers"], PlayStatsTopItem);
	        this.topTags = this.convertValues(source["topTags"], PlayStatsTopItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	
	export class RecentlyRemovedEntry {
	    id: string;
	    game: Game;
	    removedAt: string;
	    expiresAt: string;
	    position?: number;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new RecentlyRemovedEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.game = this.convertValues(source["game"], Game);
	        this.removedAt = source["removedAt"];
	        this.expiresAt = source["expiresAt"];
	        this.position = source["position"];
	        this.reason = source["reason"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RecoveredSession {
	    gameId: string;
	    title?: string;
	    durationSeconds: number;
	
	    static createFrom(source: any = {}) {
	        return new RecoveredSession(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.gameId = source["gameId"];
	        this.title = source["title"];
	        this.durationSeconds = source["durationSeconds"];
	    }
	}
	
	
	export class SaveCloudSyncSettingsRequest {
	    enabled: boolean;
	    provider: string;
	    localFolderPath?: string;
	    webdavUrl?: string;
	    webdavUsername?: string;
	    webdavPassword?: string;
	    clearPassword?: boolean;
	    autoBackupOnExit: boolean;
	    maxBackupsPerGame: number;
	    autoSyncAfterBackup?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SaveCloudSyncSettingsRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.provider = source["provider"];
	        this.localFolderPath = source["localFolderPath"];
	        this.webdavUrl = source["webdavUrl"];
	        this.webdavUsername = source["webdavUsername"];
	        this.webdavPassword = source["webdavPassword"];
	        this.clearPassword = source["clearPassword"];
	        this.autoBackupOnExit = source["autoBackupOnExit"];
	        this.maxBackupsPerGame = source["maxBackupsPerGame"];
	        this.autoSyncAfterBackup = source["autoSyncAfterBackup"];
	    }
	}
	export class SavePathCandidate {
	    path: string;
	    portablePath?: string;
	    reason: string;
	    engine?: string;
	    fileCount: number;
	    latestModifiedAt?: string;
	    confidence: string;
	
	    static createFrom(source: any = {}) {
	        return new SavePathCandidate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.portablePath = source["portablePath"];
	        this.reason = source["reason"];
	        this.engine = source["engine"];
	        this.fileCount = source["fileCount"];
	        this.latestModifiedAt = source["latestModifiedAt"];
	        this.confidence = source["confidence"];
	    }
	}
	export class SessionObservation {
	    gameId: string;
	    sessionId: string;
	    seconds: number;
	    observedAt: string;
	    state: string;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new SessionObservation(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.gameId = source["gameId"];
	        this.sessionId = source["sessionId"];
	        this.seconds = source["seconds"];
	        this.observedAt = source["observedAt"];
	        this.state = source["state"];
	        this.reason = source["reason"];
	    }
	}
	export class SteamGameCandidate {
	    appId: number;
	    name: string;
	    installDir?: string;
	    executablePath?: string;
	    executableOptions?: string[];
	    launchUrl?: string;
	    hasPlaytime: boolean;
	    playtimeMinutes: number;
	    playtimeSeconds: number;
	    lastPlayedAt?: string;
	    iconUrl?: string;
	    headerImageUrl?: string;
	    tags?: string[];
	    isVisualNovel?: boolean;
	    source: string;
	    matchedGameId?: string;
	    matchedGameTitle?: string;
	    alreadyImported?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SteamGameCandidate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.appId = source["appId"];
	        this.name = source["name"];
	        this.installDir = source["installDir"];
	        this.executablePath = source["executablePath"];
	        this.executableOptions = source["executableOptions"];
	        this.launchUrl = source["launchUrl"];
	        this.hasPlaytime = source["hasPlaytime"];
	        this.playtimeMinutes = source["playtimeMinutes"];
	        this.playtimeSeconds = source["playtimeSeconds"];
	        this.lastPlayedAt = source["lastPlayedAt"];
	        this.iconUrl = source["iconUrl"];
	        this.headerImageUrl = source["headerImageUrl"];
	        this.tags = source["tags"];
	        this.isVisualNovel = source["isVisualNovel"];
	        this.source = source["source"];
	        this.matchedGameId = source["matchedGameId"];
	        this.matchedGameTitle = source["matchedGameTitle"];
	        this.alreadyImported = source["alreadyImported"];
	    }
	}
	export class SteamImportApplyResult {
	    created: Game[];
	    updated: Game[];
	    skipped: number;
	
	    static createFrom(source: any = {}) {
	        return new SteamImportApplyResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.created = this.convertValues(source["created"], Game);
	        this.updated = this.convertValues(source["updated"], Game);
	        this.skipped = source["skipped"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SteamImportSelection {
	    appId: number;
	    name: string;
	    installDir?: string;
	    executablePath?: string;
	    configureLaunchMode?: boolean;
	    launchMode?: string;
	    playtimeSeconds?: number;
	    lastPlayedAt?: string;
	    headerImageUrl?: string;
	    targetGameId?: string;
	
	    static createFrom(source: any = {}) {
	        return new SteamImportSelection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.appId = source["appId"];
	        this.name = source["name"];
	        this.installDir = source["installDir"];
	        this.executablePath = source["executablePath"];
	        this.configureLaunchMode = source["configureLaunchMode"];
	        this.launchMode = source["launchMode"];
	        this.playtimeSeconds = source["playtimeSeconds"];
	        this.lastPlayedAt = source["lastPlayedAt"];
	        this.headerImageUrl = source["headerImageUrl"];
	        this.targetGameId = source["targetGameId"];
	    }
	}
	export class SteamLocalAccount {
	    id: string;
	    label: string;
	
	    static createFrom(source: any = {}) {
	        return new SteamLocalAccount(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	    }
	}
	export class SteamScanResult {
	    accounts?: SteamLocalAccount[];
	    selectedAccount?: string;
	    steamPath?: string;
	    source: string;
	    games: SteamGameCandidate[];
	    warnings?: string[];
	
	    static createFrom(source: any = {}) {
	        return new SteamScanResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.accounts = this.convertValues(source["accounts"], SteamLocalAccount);
	        this.selectedAccount = source["selectedAccount"];
	        this.steamPath = source["steamPath"];
	        this.source = source["source"];
	        this.games = this.convertValues(source["games"], SteamGameCandidate);
	        this.warnings = source["warnings"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	

}

export namespace extensions {
	
	export class CustomBookmark {
	    id: string;
	    name: string;
	    urlTemplate: string;
	    builtIn?: boolean;
	    icon?: string;
	
	    static createFrom(source: any = {}) {
	        return new CustomBookmark(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.urlTemplate = source["urlTemplate"];
	        this.builtIn = source["builtIn"];
	        this.icon = source["icon"];
	    }
	}
	export class Summary {
	    id: string;
	    name: string;
	    version: string;
	    kind: string;
	    domains: string[];
	    enabled: boolean;
	    searchUrl: string;
	    parser: string;
	
	    static createFrom(source: any = {}) {
	        return new Summary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.version = source["version"];
	        this.kind = source["kind"];
	        this.domains = source["domains"];
	        this.enabled = source["enabled"];
	        this.searchUrl = source["searchUrl"];
	        this.parser = source["parser"];
	    }
	}
	export class Overview {
	    bookmarks: CustomBookmark[];
	    extensions: Summary[];
	
	    static createFrom(source: any = {}) {
	        return new Overview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.bookmarks = this.convertValues(source["bookmarks"], CustomBookmark);
	        this.extensions = this.convertValues(source["extensions"], Summary);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ResolvedBookmarkURL {
	    name: string;
	    urlTemplate: string;
	    sourceKind: string;
	    note?: string;
	
	    static createFrom(source: any = {}) {
	        return new ResolvedBookmarkURL(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.urlTemplate = source["urlTemplate"];
	        this.sourceKind = source["sourceKind"];
	        this.note = source["note"];
	    }
	}

}

export namespace integration {
	
	export class ExportDictResult {
	    ok: boolean;
	    gameId?: string;
	    profileDir?: string;
	    filePath: string;
	    entryCount: number;
	    message?: string;
	
	    static createFrom(source: any = {}) {
	        return new ExportDictResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.gameId = source["gameId"];
	        this.profileDir = source["profileDir"];
	        this.filePath = source["filePath"];
	        this.entryCount = source["entryCount"];
	        this.message = source["message"];
	    }
	}
	export class TranslatorLaunchResult {
	    launched: boolean;
	    gameId?: string;
	    executablePath?: string;
	    userConfigDir?: string;
	    processId?: number;
	    runAsAdmin?: boolean;
	    message?: string;
	
	    static createFrom(source: any = {}) {
	        return new TranslatorLaunchResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.launched = source["launched"];
	        this.gameId = source["gameId"];
	        this.executablePath = source["executablePath"];
	        this.userConfigDir = source["userConfigDir"];
	        this.processId = source["processId"];
	        this.runAsAdmin = source["runAsAdmin"];
	        this.message = source["message"];
	    }
	}
	export class TranslatorToolSettings {
	    lunaPath?: string;
	    textractorPath?: string;
	    autoLaunchLuna?: boolean;
	    autoAttachTextractor?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TranslatorToolSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.lunaPath = source["lunaPath"];
	        this.textractorPath = source["textractorPath"];
	        this.autoLaunchLuna = source["autoLaunchLuna"];
	        this.autoAttachTextractor = source["autoAttachTextractor"];
	    }
	}

}

export namespace storage {
	
	export class PlayTimeAdjustmentResult {
	    ok: boolean;
	    reason?: string;
	    message?: string;
	    game?: domain.Game;
	    adjustmentSeconds: number;
	    cleared: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PlayTimeAdjustmentResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.reason = source["reason"];
	        this.message = source["message"];
	        this.game = this.convertValues(source["game"], domain.Game);
	        this.adjustmentSeconds = source["adjustmentSeconds"];
	        this.cleared = source["cleared"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TrashItemOutcome {
	    id: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new TrashItemOutcome(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.reason = source["reason"];
	    }
	}
	export class RestoreGamesResult {
	    restored: domain.Game[];
	    expired: TrashItemOutcome[];
	    conflicts: TrashItemOutcome[];
	    unavailable: TrashItemOutcome[];
	    recentlyRemoved: domain.RecentlyRemovedEntry[];
	
	    static createFrom(source: any = {}) {
	        return new RestoreGamesResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.restored = this.convertValues(source["restored"], domain.Game);
	        this.expired = this.convertValues(source["expired"], TrashItemOutcome);
	        this.conflicts = this.convertValues(source["conflicts"], TrashItemOutcome);
	        this.unavailable = this.convertValues(source["unavailable"], TrashItemOutcome);
	        this.recentlyRemoved = this.convertValues(source["recentlyRemoved"], domain.RecentlyRemovedEntry);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace updater {
	
	export class ApplyResult {
	    applied: boolean;
	    restarting: boolean;
	    manualRequired?: boolean;
	    downloadDir?: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new ApplyResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.applied = source["applied"];
	        this.restarting = source["restarting"];
	        this.manualRequired = source["manualRequired"];
	        this.downloadDir = source["downloadDir"];
	        this.message = source["message"];
	    }
	}
	export class DownloadResult {
	    version: string;
	    tagName: string;
	    archivePath: string;
	    stagedExePath: string;
	    downloadDir: string;
	    sha256: string;
	    stagedExeSha256?: string;
	    sourceLabel: string;
	    canAutoReplace: boolean;
	    manualOnlyReason?: string;
	
	    static createFrom(source: any = {}) {
	        return new DownloadResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.tagName = source["tagName"];
	        this.archivePath = source["archivePath"];
	        this.stagedExePath = source["stagedExePath"];
	        this.downloadDir = source["downloadDir"];
	        this.sha256 = source["sha256"];
	        this.stagedExeSha256 = source["stagedExeSha256"];
	        this.sourceLabel = source["sourceLabel"];
	        this.canAutoReplace = source["canAutoReplace"];
	        this.manualOnlyReason = source["manualOnlyReason"];
	    }
	}
	export class ReleaseInfo {
	    currentVersion: string;
	    latestVersion: string;
	    tagName: string;
	    name: string;
	    publishedAt?: string;
	    notes?: string;
	    releaseUrl: string;
	    assetName: string;
	    downloadUrl: string;
	    sha256?: string;
	    size?: number;
	    updateAvailable: boolean;
	    checkedSource?: string;
	    checkedAt: string;
	    canAutoReplace: boolean;
	    executableDir?: string;
	
	    static createFrom(source: any = {}) {
	        return new ReleaseInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.currentVersion = source["currentVersion"];
	        this.latestVersion = source["latestVersion"];
	        this.tagName = source["tagName"];
	        this.name = source["name"];
	        this.publishedAt = source["publishedAt"];
	        this.notes = source["notes"];
	        this.releaseUrl = source["releaseUrl"];
	        this.assetName = source["assetName"];
	        this.downloadUrl = source["downloadUrl"];
	        this.sha256 = source["sha256"];
	        this.size = source["size"];
	        this.updateAvailable = source["updateAvailable"];
	        this.checkedSource = source["checkedSource"];
	        this.checkedAt = source["checkedAt"];
	        this.canAutoReplace = source["canAutoReplace"];
	        this.executableDir = source["executableDir"];
	    }
	}

}

