export namespace authortoday {
	
	export class Book {
	    id: number;
	    title: string;
	    author: string;
	    seriesTitle: string;
	    annotation: string;
	    coverPath: string;
	    coverUrl: string;
	    workUrl: string;
	    price?: number;
	    discount?: number;
	    status: string;
	    likeCount: number;
	    viewCount: number;
	    commentCount: number;
	    textLength: number;
	    isExclusive: boolean;
	    adultOnly: boolean;
	    tags: string[];
	
	    static createFrom(source: any = {}) {
	        return new Book(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.author = source["author"];
	        this.seriesTitle = source["seriesTitle"];
	        this.annotation = source["annotation"];
	        this.coverPath = source["coverPath"];
	        this.coverUrl = source["coverUrl"];
	        this.workUrl = source["workUrl"];
	        this.price = source["price"];
	        this.discount = source["discount"];
	        this.status = source["status"];
	        this.likeCount = source["likeCount"];
	        this.viewCount = source["viewCount"];
	        this.commentCount = source["commentCount"];
	        this.textLength = source["textLength"];
	        this.isExclusive = source["isExclusive"];
	        this.adultOnly = source["adultOnly"];
	        this.tags = source["tags"];
	    }
	}
	export class CatalogResponse {
	    category: string;
	    page: number;
	    isLastPage: boolean;
	    totalCount: number;
	    items: Book[];
	    fetchedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new CatalogResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.category = source["category"];
	        this.page = source["page"];
	        this.isLastPage = source["isLastPage"];
	        this.totalCount = source["totalCount"];
	        this.items = this.convertValues(source["items"], Book);
	        this.fetchedAt = source["fetchedAt"];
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

export namespace gdrive {
	
	export class SyncStatus {
	    hasCredentials: boolean;
	    clientId: string;
	    hasClientSecret: boolean;
	    connected: boolean;
	    needsReconnect: boolean;
	    lastError: string;
	    accountEmail: string;
	    accountName: string;
	    tokenExpiryMs: number;
	    hasRefreshToken: boolean;
	    booksFolderId: string;
	    booksFolderName: string;
	    booksFolderPath: string;
	
	    static createFrom(source: any = {}) {
	        return new SyncStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hasCredentials = source["hasCredentials"];
	        this.clientId = source["clientId"];
	        this.hasClientSecret = source["hasClientSecret"];
	        this.connected = source["connected"];
	        this.needsReconnect = source["needsReconnect"];
	        this.lastError = source["lastError"];
	        this.accountEmail = source["accountEmail"];
	        this.accountName = source["accountName"];
	        this.tokenExpiryMs = source["tokenExpiryMs"];
	        this.hasRefreshToken = source["hasRefreshToken"];
	        this.booksFolderId = source["booksFolderId"];
	        this.booksFolderName = source["booksFolderName"];
	        this.booksFolderPath = source["booksFolderPath"];
	    }
	}
	export class AutoImportResult {
	    found: boolean;
	    filePath: string;
	    fileName: string;
	    status: SyncStatus;
	
	    static createFrom(source: any = {}) {
	        return new AutoImportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.found = source["found"];
	        this.filePath = source["filePath"];
	        this.fileName = source["fileName"];
	        this.status = this.convertValues(source["status"], SyncStatus);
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
	export class DriveFile {
	    id: string;
	    name: string;
	    mimeType: string;
	    size: number;
	    md5Checksum: string;
	    modifiedTime: string;
	    modifiedMs: number;
	    parents?: string[];
	    trashed: boolean;
	    isFolder: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DriveFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.mimeType = source["mimeType"];
	        this.size = source["size"];
	        this.md5Checksum = source["md5Checksum"];
	        this.modifiedTime = source["modifiedTime"];
	        this.modifiedMs = source["modifiedMs"];
	        this.parents = source["parents"];
	        this.trashed = source["trashed"];
	        this.isFolder = source["isFolder"];
	    }
	}
	export class BookMatch {
	    localBookId: number;
	    localTitle: string;
	    localAuthor: string;
	    localFilename: string;
	    localMd5: string;
	    localDriveFileId: string;
	    remoteFile?: DriveFile;
	    matchedBy: string;
	    needsLink: boolean;
	    contentChanged: boolean;
	
	    static createFrom(source: any = {}) {
	        return new BookMatch(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.localBookId = source["localBookId"];
	        this.localTitle = source["localTitle"];
	        this.localAuthor = source["localAuthor"];
	        this.localFilename = source["localFilename"];
	        this.localMd5 = source["localMd5"];
	        this.localDriveFileId = source["localDriveFileId"];
	        this.remoteFile = this.convertValues(source["remoteFile"], DriveFile);
	        this.matchedBy = source["matchedBy"];
	        this.needsLink = source["needsLink"];
	        this.contentChanged = source["contentChanged"];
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
	export class FolderCandidate {
	    id: string;
	    name: string;
	    path: string;
	    reason: string;
	    score: number;
	
	    static createFrom(source: any = {}) {
	        return new FolderCandidate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.path = source["path"];
	        this.reason = source["reason"];
	        this.score = source["score"];
	    }
	}
	export class DiscoveryResult {
	    booksCandidates: FolderCandidate[];
	
	    static createFrom(source: any = {}) {
	        return new DiscoveryResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.booksCandidates = this.convertValues(source["booksCandidates"], FolderCandidate);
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
	export class DriveBreadcrumb {
	    id: string;
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new DriveBreadcrumb(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	    }
	}
	
	
	export class FolderListing {
	    current: DriveFile;
	    breadcrumbs: DriveBreadcrumb[];
	    folders: DriveFile[];
	    files: DriveFile[];
	
	    static createFrom(source: any = {}) {
	        return new FolderListing(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.current = this.convertValues(source["current"], DriveFile);
	        this.breadcrumbs = this.convertValues(source["breadcrumbs"], DriveBreadcrumb);
	        this.folders = this.convertValues(source["folders"], DriveFile);
	        this.files = this.convertValues(source["files"], DriveFile);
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

export namespace langlayer {
	
	export class GenerateResult {
	    bookId: number;
	    layer?: models.BookLayer;
	    status: string;
	    queued: boolean;
	    preservedExisting: boolean;
	    entriesCount: number;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new GenerateResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.bookId = source["bookId"];
	        this.layer = this.convertValues(source["layer"], models.BookLayer);
	        this.status = source["status"];
	        this.queued = source["queued"];
	        this.preservedExisting = source["preservedExisting"];
	        this.entriesCount = source["entriesCount"];
	        this.message = source["message"];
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
	export class LayerCheckPrompt {
	    sentence: string;
	    distractors: string[];
	
	    static createFrom(source: any = {}) {
	        return new LayerCheckPrompt(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sentence = source["sentence"];
	        this.distractors = source["distractors"];
	    }
	}
	export class LayerGloss {
	    ru: string;
	    hint: string;
	    ipa: string;
	
	    static createFrom(source: any = {}) {
	        return new LayerGloss(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ru = source["ru"];
	        this.hint = source["hint"];
	        this.ipa = source["ipa"];
	    }
	}
	export class LayerEntry {
	    entryId: string;
	    stage: number;
	    kind: string;
	    priority: number;
	    audioRef?: string;
	    chapterIdx: number;
	    charOffset: number;
	    lengthCp: number;
	    sourceText: string;
	    targetText: string;
	    lemma: string;
	    textAnchor: models.TextQuoteSelector;
	    gloss: LayerGloss;
	    checkPrompt: LayerCheckPrompt;
	
	    static createFrom(source: any = {}) {
	        return new LayerEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.entryId = source["entryId"];
	        this.stage = source["stage"];
	        this.kind = source["kind"];
	        this.priority = source["priority"];
	        this.audioRef = source["audioRef"];
	        this.chapterIdx = source["chapterIdx"];
	        this.charOffset = source["charOffset"];
	        this.lengthCp = source["lengthCp"];
	        this.sourceText = source["sourceText"];
	        this.targetText = source["targetText"];
	        this.lemma = source["lemma"];
	        this.textAnchor = this.convertValues(source["textAnchor"], models.TextQuoteSelector);
	        this.gloss = this.convertValues(source["gloss"], LayerGloss);
	        this.checkPrompt = this.convertValues(source["checkPrompt"], LayerCheckPrompt);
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

export namespace main {
	
	export class DirectSyncStatusView {
	    running: boolean;
	    lanEnabled: boolean;
	    ip: string;
	    port: number;
	    deviceId: string;
	    deviceName: string;
	    code?: string;
	    sas?: string;
	    qrDataUrl?: string;
	    expiresAtMs?: number;
	    pairedDevices: sync.PairedDevice[];
	    hubHasData: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new DirectSyncStatusView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.running = source["running"];
	        this.lanEnabled = source["lanEnabled"];
	        this.ip = source["ip"];
	        this.port = source["port"];
	        this.deviceId = source["deviceId"];
	        this.deviceName = source["deviceName"];
	        this.code = source["code"];
	        this.sas = source["sas"];
	        this.qrDataUrl = source["qrDataUrl"];
	        this.expiresAtMs = source["expiresAtMs"];
	        this.pairedDevices = this.convertValues(source["pairedDevices"], sync.PairedDevice);
	        this.hubHasData = source["hubHasData"];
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
	export class ShareBookResult {
	    book: models.Book;
	    alreadyExists: boolean;
	    targetProfileId: string;
	
	    static createFrom(source: any = {}) {
	        return new ShareBookResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.book = this.convertValues(source["book"], models.Book);
	        this.alreadyExists = source["alreadyExists"];
	        this.targetProfileId = source["targetProfileId"];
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
	export class SyncProfileView {
	    activeTransport: string;
	    displayName: string;
	    connected: boolean;
	    needsReconnect: boolean;
	    accountLabel: string;
	    rootPath: string;
	    syncMetadata: boolean;
	    syncBookFiles: boolean;
	    lastSyncAt: number;
	    deviceId: string;
	    hasYandexClientId: boolean;
	    hasGDriveCredentials: boolean;
	    gdriveReady: boolean;
	    hasGDrivePublicCredentials: boolean;
	    gdrivePublicReady: boolean;
	    gdriveLegacyConnected: boolean;
	    pairedDevices?: sync.PairedDevice[];
	    directLanEnabled: boolean;
	    directServerRunning: boolean;
	    directHubHasData: boolean;
	    lastError?: string;
	
	    static createFrom(source: any = {}) {
	        return new SyncProfileView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.activeTransport = source["activeTransport"];
	        this.displayName = source["displayName"];
	        this.connected = source["connected"];
	        this.needsReconnect = source["needsReconnect"];
	        this.accountLabel = source["accountLabel"];
	        this.rootPath = source["rootPath"];
	        this.syncMetadata = source["syncMetadata"];
	        this.syncBookFiles = source["syncBookFiles"];
	        this.lastSyncAt = source["lastSyncAt"];
	        this.deviceId = source["deviceId"];
	        this.hasYandexClientId = source["hasYandexClientId"];
	        this.hasGDriveCredentials = source["hasGDriveCredentials"];
	        this.gdriveReady = source["gdriveReady"];
	        this.hasGDrivePublicCredentials = source["hasGDrivePublicCredentials"];
	        this.gdrivePublicReady = source["gdrivePublicReady"];
	        this.gdriveLegacyConnected = source["gdriveLegacyConnected"];
	        this.pairedDevices = this.convertValues(source["pairedDevices"], sync.PairedDevice);
	        this.directLanEnabled = source["directLanEnabled"];
	        this.directServerRunning = source["directServerRunning"];
	        this.directHubHasData = source["directHubHasData"];
	        this.lastError = source["lastError"];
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
	export class YandexAuthorizeInfo {
	    authorizeUrl: string;
	    verifier: string;
	
	    static createFrom(source: any = {}) {
	        return new YandexAuthorizeInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.authorizeUrl = source["authorizeUrl"];
	        this.verifier = source["verifier"];
	    }
	}

}

export namespace models {
	
	export class AppearanceSettings {
	    backgroundColor: string;
	    textColor: string;
	    backgroundImage: string;
	    fontFamily: string;
	    fontSize: number;
	    lineHeight: number;
	    columnWidth: number;
	    readingMode: string;
	    readingRuler: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AppearanceSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.backgroundColor = source["backgroundColor"];
	        this.textColor = source["textColor"];
	        this.backgroundImage = source["backgroundImage"];
	        this.fontFamily = source["fontFamily"];
	        this.fontSize = source["fontSize"];
	        this.lineHeight = source["lineHeight"];
	        this.columnWidth = source["columnWidth"];
	        this.readingMode = source["readingMode"];
	        this.readingRuler = source["readingRuler"];
	    }
	}
	export class Book {
	    id: number;
	    title: string;
	    author: string;
	    series: string;
	    seriesIndex: number;
	    format: string;
	    filePath: string;
	    fileHash: string;
	    fileMd5: string;
	    coverUrl: string;
	    driveFileId: string;
	    poFileId: string;
	    poSplitIdx: number;
	    filename: string;
	    syncTimestampMs: number;
	    chapterIdx: number;
	    charOffset: number;
	    textAnchor: string;
	    progressPercent: number;
	    addedAt: number;
	    lastOpenedAt: number;
	    catalogTitle: string;
	    catalogGenres: string[];
	    sequenceName: string;
	    sequenceNum: string;
	    catalogSequence: string;
	    descriptionRu: string;
	    tagsRu: string[];
	    settingToneRu: string[];
	    codeCheck: string;
	    sverka: string;
	    isMetaNormalized: boolean;
	    isCatalogEnriched: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Book(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.author = source["author"];
	        this.series = source["series"];
	        this.seriesIndex = source["seriesIndex"];
	        this.format = source["format"];
	        this.filePath = source["filePath"];
	        this.fileHash = source["fileHash"];
	        this.fileMd5 = source["fileMd5"];
	        this.coverUrl = source["coverUrl"];
	        this.driveFileId = source["driveFileId"];
	        this.poFileId = source["poFileId"];
	        this.poSplitIdx = source["poSplitIdx"];
	        this.filename = source["filename"];
	        this.syncTimestampMs = source["syncTimestampMs"];
	        this.chapterIdx = source["chapterIdx"];
	        this.charOffset = source["charOffset"];
	        this.textAnchor = source["textAnchor"];
	        this.progressPercent = source["progressPercent"];
	        this.addedAt = source["addedAt"];
	        this.lastOpenedAt = source["lastOpenedAt"];
	        this.catalogTitle = source["catalogTitle"];
	        this.catalogGenres = source["catalogGenres"];
	        this.sequenceName = source["sequenceName"];
	        this.sequenceNum = source["sequenceNum"];
	        this.catalogSequence = source["catalogSequence"];
	        this.descriptionRu = source["descriptionRu"];
	        this.tagsRu = source["tagsRu"];
	        this.settingToneRu = source["settingToneRu"];
	        this.codeCheck = source["codeCheck"];
	        this.sverka = source["sverka"];
	        this.isMetaNormalized = source["isMetaNormalized"];
	        this.isCatalogEnriched = source["isCatalogEnriched"];
	    }
	}
	export class BookLayer {
	    id: number;
	    bookId: number;
	    layerId: string;
	    schemaVersion: number;
	    status: string;
	    fileHash: string;
	    fileMd5: string;
	    filename: string;
	    format: string;
	    localPath: string;
	    driveFileId: string;
	    generatorEngine: string;
	    generatorModel: string;
	    entriesCount: number;
	    errorMessage: string;
	    createdAt: number;
	    updatedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new BookLayer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.bookId = source["bookId"];
	        this.layerId = source["layerId"];
	        this.schemaVersion = source["schemaVersion"];
	        this.status = source["status"];
	        this.fileHash = source["fileHash"];
	        this.fileMd5 = source["fileMd5"];
	        this.filename = source["filename"];
	        this.format = source["format"];
	        this.localPath = source["localPath"];
	        this.driveFileId = source["driveFileId"];
	        this.generatorEngine = source["generatorEngine"];
	        this.generatorModel = source["generatorModel"];
	        this.entriesCount = source["entriesCount"];
	        this.errorMessage = source["errorMessage"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class ChapterSummary {
	    index: number;
	    id: string;
	    title: string;
	    charLength: number;
	    startChar: number;
	    startPct: number;
	    endPct: number;
	
	    static createFrom(source: any = {}) {
	        return new ChapterSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.id = source["id"];
	        this.title = source["title"];
	        this.charLength = source["charLength"];
	        this.startChar = source["startChar"];
	        this.startPct = source["startPct"];
	        this.endPct = source["endPct"];
	    }
	}
	export class TOCItem {
	    id: string;
	    title: string;
	    level: number;
	    chapterIdx: number;
	
	    static createFrom(source: any = {}) {
	        return new TOCItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.level = source["level"];
	        this.chapterIdx = source["chapterIdx"];
	    }
	}
	export class BookManifest {
	    book: Book;
	    toc: TOCItem[];
	    chapters: ChapterSummary[];
	    totalChars: number;
	
	    static createFrom(source: any = {}) {
	        return new BookManifest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.book = this.convertValues(source["book"], Book);
	        this.toc = this.convertValues(source["toc"], TOCItem);
	        this.chapters = this.convertValues(source["chapters"], ChapterSummary);
	        this.totalChars = source["totalChars"];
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
	export class Bookmark {
	    id: number;
	    syncId: string;
	    bookId: number;
	    chapterIdx: number;
	    charOffset: number;
	    textAnchor: string;
	    excerpt: string;
	    note: string;
	    progressPercent: number;
	    createdAt: number;
	    updatedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new Bookmark(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.syncId = source["syncId"];
	        this.bookId = source["bookId"];
	        this.chapterIdx = source["chapterIdx"];
	        this.charOffset = source["charOffset"];
	        this.textAnchor = source["textAnchor"];
	        this.excerpt = source["excerpt"];
	        this.note = source["note"];
	        this.progressPercent = source["progressPercent"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class BookmarkItem {
	    id: number;
	    syncId: string;
	    bookId: number;
	    bookTitle: string;
	    bookAuthor: string;
	    bookFilename: string;
	    bookFileMd5: string;
	    chapterIdx: number;
	    charOffset: number;
	    textAnchor: string;
	    excerpt: string;
	    note: string;
	    progressPercent: number;
	    createdAt: number;
	    updatedAt: number;
	    isOrphan: boolean;
	    orphanQuoteId: number;
	
	    static createFrom(source: any = {}) {
	        return new BookmarkItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.syncId = source["syncId"];
	        this.bookId = source["bookId"];
	        this.bookTitle = source["bookTitle"];
	        this.bookAuthor = source["bookAuthor"];
	        this.bookFilename = source["bookFilename"];
	        this.bookFileMd5 = source["bookFileMd5"];
	        this.chapterIdx = source["chapterIdx"];
	        this.charOffset = source["charOffset"];
	        this.textAnchor = source["textAnchor"];
	        this.excerpt = source["excerpt"];
	        this.note = source["note"];
	        this.progressPercent = source["progressPercent"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.isOrphan = source["isOrphan"];
	        this.orphanQuoteId = source["orphanQuoteId"];
	    }
	}
	export class ChapterContent {
	    bookId: number;
	    index: number;
	    id: string;
	    title: string;
	    html: string;
	    charLength: number;
	    startChar: number;
	    totalChars: number;
	    startPct: number;
	    endPct: number;
	
	    static createFrom(source: any = {}) {
	        return new ChapterContent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.bookId = source["bookId"];
	        this.index = source["index"];
	        this.id = source["id"];
	        this.title = source["title"];
	        this.html = source["html"];
	        this.charLength = source["charLength"];
	        this.startChar = source["startChar"];
	        this.totalChars = source["totalChars"];
	        this.startPct = source["startPct"];
	        this.endPct = source["endPct"];
	    }
	}
	
	export class CreateQuoteInput {
	    uuid: string;
	    bookId: number;
	    bookFileMd5: string;
	    bookFilename: string;
	    bookTitle: string;
	    bookAuthor: string;
	    kind: string;
	    role: string;
	    text: string;
	    contextBefore: string;
	    contextAfter: string;
	    comment: string;
	    chapterIdx: number;
	    charOffset: number;
	    textAnchorJson: string;
	    progressPercent: number;
	    status: string;
	    deviceId: string;
	    tags: string[];
	
	    static createFrom(source: any = {}) {
	        return new CreateQuoteInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.uuid = source["uuid"];
	        this.bookId = source["bookId"];
	        this.bookFileMd5 = source["bookFileMd5"];
	        this.bookFilename = source["bookFilename"];
	        this.bookTitle = source["bookTitle"];
	        this.bookAuthor = source["bookAuthor"];
	        this.kind = source["kind"];
	        this.role = source["role"];
	        this.text = source["text"];
	        this.contextBefore = source["contextBefore"];
	        this.contextAfter = source["contextAfter"];
	        this.comment = source["comment"];
	        this.chapterIdx = source["chapterIdx"];
	        this.charOffset = source["charOffset"];
	        this.textAnchorJson = source["textAnchorJson"];
	        this.progressPercent = source["progressPercent"];
	        this.status = source["status"];
	        this.deviceId = source["deviceId"];
	        this.tags = source["tags"];
	    }
	}
	export class CreateTagAnchorInput {
	    uuid: string;
	    name: string;
	    anchorBookId: number;
	    anchorBookMd5: string;
	    anchorChapterIdx: number;
	    anchorCharOffset: number;
	    anchorTextAnchorJson: string;
	    anchorExcerpt: string;
	
	    static createFrom(source: any = {}) {
	        return new CreateTagAnchorInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.uuid = source["uuid"];
	        this.name = source["name"];
	        this.anchorBookId = source["anchorBookId"];
	        this.anchorBookMd5 = source["anchorBookMd5"];
	        this.anchorChapterIdx = source["anchorChapterIdx"];
	        this.anchorCharOffset = source["anchorCharOffset"];
	        this.anchorTextAnchorJson = source["anchorTextAnchorJson"];
	        this.anchorExcerpt = source["anchorExcerpt"];
	    }
	}
	export class CrossCuttingAxis {
	    title: string;
	    keywords: string[];
	    bucketLabels: string[];
	    quoteIds: number[];
	    representative: string;
	    description: string;
	    confidence: number;
	
	    static createFrom(source: any = {}) {
	        return new CrossCuttingAxis(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.keywords = source["keywords"];
	        this.bucketLabels = source["bucketLabels"];
	        this.quoteIds = source["quoteIds"];
	        this.representative = source["representative"];
	        this.description = source["description"];
	        this.confidence = source["confidence"];
	    }
	}
	export class FontInfo {
	    name: string;
	    family: string;
	    fileName: string;
	    url: string;
	    format: string;
	
	    static createFrom(source: any = {}) {
	        return new FontInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.family = source["family"];
	        this.fileName = source["fileName"];
	        this.url = source["url"];
	        this.format = source["format"];
	    }
	}
	export class FootnoteContent {
	    id: string;
	    title: string;
	    html: string;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new FootnoteContent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.html = source["html"];
	        this.text = source["text"];
	    }
	}
	export class LLMProbeResult {
	    available: boolean;
	    baseUrl: string;
	    models: string[];
	    selectedModel: string;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new LLMProbeResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.baseUrl = source["baseUrl"];
	        this.models = source["models"];
	        this.selectedModel = source["selectedModel"];
	        this.error = source["error"];
	    }
	}
	export class LanguageSettings {
	    enabled: boolean;
	    densityPreset: string;
	    profile: string;
	    checkWindowChapters: number;
	    ttsVoiceUri: string;
	
	    static createFrom(source: any = {}) {
	        return new LanguageSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.densityPreset = source["densityPreset"];
	        this.profile = source["profile"];
	        this.checkWindowChapters = source["checkWindowChapters"];
	        this.ttsVoiceUri = source["ttsVoiceUri"];
	    }
	}
	export class MarkdownExportRequest {
	    scope: string;
	    tag: string;
	    metaTagId: number;
	    status: string;
	    role: string;
	    bookId: number;
	    includeContext: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MarkdownExportRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.scope = source["scope"];
	        this.tag = source["tag"];
	        this.metaTagId = source["metaTagId"];
	        this.status = source["status"];
	        this.role = source["role"];
	        this.bookId = source["bookId"];
	        this.includeContext = source["includeContext"];
	    }
	}
	export class MarkdownExportResult {
	    filename: string;
	    title: string;
	    markdown: string;
	    quoteCount: number;
	
	    static createFrom(source: any = {}) {
	        return new MarkdownExportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.filename = source["filename"];
	        this.title = source["title"];
	        this.markdown = source["markdown"];
	        this.quoteCount = source["quoteCount"];
	    }
	}
	export class MetaTag {
	    id: number;
	    uuid: string;
	    name: string;
	    normalizedName: string;
	    source: string;
	    memberTagIds: number[];
	    createdAt: number;
	    updatedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new MetaTag(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.uuid = source["uuid"];
	        this.name = source["name"];
	        this.normalizedName = source["normalizedName"];
	        this.source = source["source"];
	        this.memberTagIds = source["memberTagIds"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class MetaTagProposal {
	    suggestedName: string;
	    memberTagIds: number[];
	    memberTagNames: string[];
	    coOccurrenceCount: number;
	    confidence: number;
	    rationale: string;
	    actionType: string;
	    existingMetaTagId: number;
	    existingMetaTagName: string;
	
	    static createFrom(source: any = {}) {
	        return new MetaTagProposal(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.suggestedName = source["suggestedName"];
	        this.memberTagIds = source["memberTagIds"];
	        this.memberTagNames = source["memberTagNames"];
	        this.coOccurrenceCount = source["coOccurrenceCount"];
	        this.confidence = source["confidence"];
	        this.rationale = source["rationale"];
	        this.actionType = source["actionType"];
	        this.existingMetaTagId = source["existingMetaTagId"];
	        this.existingMetaTagName = source["existingMetaTagName"];
	    }
	}
	export class OPDSCatalog {
	    id: number;
	    name: string;
	    url: string;
	    username: string;
	    password: string;
	    isBuiltin: boolean;
	    builtinKey: string;
	    sortOrder: number;
	    lastUsedAt: number;
	    createdAt: number;
	    updatedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new OPDSCatalog(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.url = source["url"];
	        this.username = source["username"];
	        this.password = source["password"];
	        this.isBuiltin = source["isBuiltin"];
	        this.builtinKey = source["builtinKey"];
	        this.sortOrder = source["sortOrder"];
	        this.lastUsedAt = source["lastUsedAt"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class Preset {
	    id: number;
	    slot: number;
	    name: string;
	    settingsJson: string;
	    updatedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new Preset(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.slot = source["slot"];
	        this.name = source["name"];
	        this.settingsJson = source["settingsJson"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class QuoteTag {
	    id: number;
	    uuid: string;
	    name: string;
	    normalizedName: string;
	    isAnchor: boolean;
	    anchorBookId: number;
	    anchorBookMd5: string;
	    anchorChapterIdx: number;
	    anchorCharOffset: number;
	    anchorTextAnchorJson: string;
	    anchorExcerpt: string;
	    syncStatus: string;
	    createdAt: number;
	    updatedAt: number;
	    deletedAt: number;
	    quoteCount: number;
	
	    static createFrom(source: any = {}) {
	        return new QuoteTag(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.uuid = source["uuid"];
	        this.name = source["name"];
	        this.normalizedName = source["normalizedName"];
	        this.isAnchor = source["isAnchor"];
	        this.anchorBookId = source["anchorBookId"];
	        this.anchorBookMd5 = source["anchorBookMd5"];
	        this.anchorChapterIdx = source["anchorChapterIdx"];
	        this.anchorCharOffset = source["anchorCharOffset"];
	        this.anchorTextAnchorJson = source["anchorTextAnchorJson"];
	        this.anchorExcerpt = source["anchorExcerpt"];
	        this.syncStatus = source["syncStatus"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.deletedAt = source["deletedAt"];
	        this.quoteCount = source["quoteCount"];
	    }
	}
	export class Quote {
	    id: number;
	    uuid: string;
	    bookId: number;
	    bookFileMd5: string;
	    bookFilename: string;
	    bookTitle: string;
	    bookAuthor: string;
	    kind: string;
	    role: string;
	    text: string;
	    contextBefore: string;
	    contextAfter: string;
	    comment: string;
	    chapterIdx: number;
	    charOffset: number;
	    textAnchorJson: string;
	    progressPercent: number;
	    status: string;
	    syncStatus: string;
	    deviceId: string;
	    createdAt: number;
	    updatedAt: number;
	    deletedAt: number;
	    tags: QuoteTag[];
	
	    static createFrom(source: any = {}) {
	        return new Quote(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.uuid = source["uuid"];
	        this.bookId = source["bookId"];
	        this.bookFileMd5 = source["bookFileMd5"];
	        this.bookFilename = source["bookFilename"];
	        this.bookTitle = source["bookTitle"];
	        this.bookAuthor = source["bookAuthor"];
	        this.kind = source["kind"];
	        this.role = source["role"];
	        this.text = source["text"];
	        this.contextBefore = source["contextBefore"];
	        this.contextAfter = source["contextAfter"];
	        this.comment = source["comment"];
	        this.chapterIdx = source["chapterIdx"];
	        this.charOffset = source["charOffset"];
	        this.textAnchorJson = source["textAnchorJson"];
	        this.progressPercent = source["progressPercent"];
	        this.status = source["status"];
	        this.syncStatus = source["syncStatus"];
	        this.deviceId = source["deviceId"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.deletedAt = source["deletedAt"];
	        this.tags = this.convertValues(source["tags"], QuoteTag);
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
	export class QuoteFilter {
	    bookId: number;
	    bookFileMd5: string;
	    kind: string;
	    role: string;
	    status: string;
	    tag: string;
	    includeDeleted: boolean;
	
	    static createFrom(source: any = {}) {
	        return new QuoteFilter(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.bookId = source["bookId"];
	        this.bookFileMd5 = source["bookFileMd5"];
	        this.kind = source["kind"];
	        this.role = source["role"];
	        this.status = source["status"];
	        this.tag = source["tag"];
	        this.includeDeleted = source["includeDeleted"];
	    }
	}
	
	export class ReadingHistoryEntry {
	    id: number;
	    bookId: number;
	    chapterIdx: number;
	    charOffset: number;
	    textAnchor: string;
	    progressPercent: number;
	    source: string;
	    recordedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new ReadingHistoryEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.bookId = source["bookId"];
	        this.chapterIdx = source["chapterIdx"];
	        this.charOffset = source["charOffset"];
	        this.textAnchor = source["textAnchor"];
	        this.progressPercent = source["progressPercent"];
	        this.source = source["source"];
	        this.recordedAt = source["recordedAt"];
	    }
	}
	export class RecordVocabEventInput {
	    eventUuid: string;
	    entityUuid: string;
	    lemma: string;
	    displayText: string;
	    bookFileHash: string;
	    bookFileMd5: string;
	    entryId: string;
	    type: string;
	    timestampMs: number;
	    deviceId: string;
	
	    static createFrom(source: any = {}) {
	        return new RecordVocabEventInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.eventUuid = source["eventUuid"];
	        this.entityUuid = source["entityUuid"];
	        this.lemma = source["lemma"];
	        this.displayText = source["displayText"];
	        this.bookFileHash = source["bookFileHash"];
	        this.bookFileMd5 = source["bookFileMd5"];
	        this.entryId = source["entryId"];
	        this.type = source["type"];
	        this.timestampMs = source["timestampMs"];
	        this.deviceId = source["deviceId"];
	    }
	}
	export class ReflectionButtonState {
	    state: string;
	    totalQuotes: number;
	    newQuotesCount: number;
	    lastRunId: number;
	    lastRunAtMs: number;
	    daysSinceRun: number;
	    thresholdDays: number;
	    label: string;
	    hint: string;
	
	    static createFrom(source: any = {}) {
	        return new ReflectionButtonState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.totalQuotes = source["totalQuotes"];
	        this.newQuotesCount = source["newQuotesCount"];
	        this.lastRunId = source["lastRunId"];
	        this.lastRunAtMs = source["lastRunAtMs"];
	        this.daysSinceRun = source["daysSinceRun"];
	        this.thresholdDays = source["thresholdDays"];
	        this.label = source["label"];
	        this.hint = source["hint"];
	    }
	}
	export class ReflectionClusterView {
	    id: number;
	    runId: number;
	    title: string;
	    representative: string;
	    representativeId: number;
	    keywords: string[];
	    quoteIds: number[];
	    tagNames: string[];
	    isCrossCutting: boolean;
	    lowDataNotice: string;
	    confidenceScore: number;
	    insight: string;
	
	    static createFrom(source: any = {}) {
	        return new ReflectionClusterView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.runId = source["runId"];
	        this.title = source["title"];
	        this.representative = source["representative"];
	        this.representativeId = source["representativeId"];
	        this.keywords = source["keywords"];
	        this.quoteIds = source["quoteIds"];
	        this.tagNames = source["tagNames"];
	        this.isCrossCutting = source["isCrossCutting"];
	        this.lowDataNotice = source["lowDataNotice"];
	        this.confidenceScore = source["confidenceScore"];
	        this.insight = source["insight"];
	    }
	}
	export class ReflectionLLMSettings {
	    enabled: boolean;
	    baseUrl: string;
	    model: string;
	    timeoutSeconds: number;
	
	    static createFrom(source: any = {}) {
	        return new ReflectionLLMSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.baseUrl = source["baseUrl"];
	        this.model = source["model"];
	        this.timeoutSeconds = source["timeoutSeconds"];
	    }
	}
	export class ReflectionNote {
	    id: number;
	    uuid: string;
	    title: string;
	    body: string;
	    status: string;
	    tagsJson: string;
	    createdAt: number;
	    updatedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new ReflectionNote(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.uuid = source["uuid"];
	        this.title = source["title"];
	        this.body = source["body"];
	        this.status = source["status"];
	        this.tagsJson = source["tagsJson"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class ReflectionRun {
	    id: number;
	    triggerMode: string;
	    status: string;
	    quotesScanned: number;
	    clustersFound: number;
	    usedLlm: boolean;
	    llmModel: string;
	    summaryJson: string;
	    errorText: string;
	    startedAt: number;
	    finishedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new ReflectionRun(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.triggerMode = source["triggerMode"];
	        this.status = source["status"];
	        this.quotesScanned = source["quotesScanned"];
	        this.clustersFound = source["clustersFound"];
	        this.usedLlm = source["usedLlm"];
	        this.llmModel = source["llmModel"];
	        this.summaryJson = source["summaryJson"];
	        this.errorText = source["errorText"];
	        this.startedAt = source["startedAt"];
	        this.finishedAt = source["finishedAt"];
	    }
	}
	export class SemanticMatrixRow {
	    key: string;
	    kind: string;
	    label: string;
	    normalized: string;
	    metaTagId: number;
	    memberTags: string[];
	    total: number;
	    yellowCount: number;
	    greenCount: number;
	    redCount: number;
	    emptyRoles: string[];
	    hasSkew: boolean;
	    skewSeverity: string;
	    lowData: boolean;
	    lowDataNotice: string;
	    alertMessage: string;
	
	    static createFrom(source: any = {}) {
	        return new SemanticMatrixRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.kind = source["kind"];
	        this.label = source["label"];
	        this.normalized = source["normalized"];
	        this.metaTagId = source["metaTagId"];
	        this.memberTags = source["memberTags"];
	        this.total = source["total"];
	        this.yellowCount = source["yellowCount"];
	        this.greenCount = source["greenCount"];
	        this.redCount = source["redCount"];
	        this.emptyRoles = source["emptyRoles"];
	        this.hasSkew = source["hasSkew"];
	        this.skewSeverity = source["skewSeverity"];
	        this.lowData = source["lowData"];
	        this.lowDataNotice = source["lowDataNotice"];
	        this.alertMessage = source["alertMessage"];
	    }
	}
	export class SingletonCandidate {
	    quoteId: number;
	    text: string;
	    role: string;
	    tags: string[];
	    keywords: string[];
	    lowDataNotice: string;
	
	    static createFrom(source: any = {}) {
	        return new SingletonCandidate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.quoteId = source["quoteId"];
	        this.text = source["text"];
	        this.role = source["role"];
	        this.tags = source["tags"];
	        this.keywords = source["keywords"];
	        this.lowDataNotice = source["lowDataNotice"];
	    }
	}
	export class ReflectionSummary {
	    overview: string;
	    quotesScanned: number;
	    tagsScanned: number;
	    hasEnoughData: boolean;
	    lowDataNotice: string;
	    llmStatus: string;
	    llmMessage: string;
	    llmModel: string;
	    clusters: ReflectionClusterView[];
	    singletons: SingletonCandidate[];
	    metaTagProposals: MetaTagProposal[];
	    matrixRows: SemanticMatrixRow[];
	    crossCuttingAxes: CrossCuttingAxis[];
	
	    static createFrom(source: any = {}) {
	        return new ReflectionSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.overview = source["overview"];
	        this.quotesScanned = source["quotesScanned"];
	        this.tagsScanned = source["tagsScanned"];
	        this.hasEnoughData = source["hasEnoughData"];
	        this.lowDataNotice = source["lowDataNotice"];
	        this.llmStatus = source["llmStatus"];
	        this.llmMessage = source["llmMessage"];
	        this.llmModel = source["llmModel"];
	        this.clusters = this.convertValues(source["clusters"], ReflectionClusterView);
	        this.singletons = this.convertValues(source["singletons"], SingletonCandidate);
	        this.metaTagProposals = this.convertValues(source["metaTagProposals"], MetaTagProposal);
	        this.matrixRows = this.convertValues(source["matrixRows"], SemanticMatrixRow);
	        this.crossCuttingAxes = this.convertValues(source["crossCuttingAxes"], CrossCuttingAxis);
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
	export class ReflectionRunDetail {
	    run: ReflectionRun;
	    clusters: ReflectionClusterView[];
	    summary: ReflectionSummary;
	
	    static createFrom(source: any = {}) {
	        return new ReflectionRunDetail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.run = this.convertValues(source["run"], ReflectionRun);
	        this.clusters = this.convertValues(source["clusters"], ReflectionClusterView);
	        this.summary = this.convertValues(source["summary"], ReflectionSummary);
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
	
	export class ReflectionWorkspaceData {
	    buttonState: ReflectionButtonState;
	    llmSettings: ReflectionLLMSettings;
	    latestRun?: ReflectionRunDetail;
	    history: ReflectionRun[];
	
	    static createFrom(source: any = {}) {
	        return new ReflectionWorkspaceData(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.buttonState = this.convertValues(source["buttonState"], ReflectionButtonState);
	        this.llmSettings = this.convertValues(source["llmSettings"], ReflectionLLMSettings);
	        this.latestRun = this.convertValues(source["latestRun"], ReflectionRunDetail);
	        this.history = this.convertValues(source["history"], ReflectionRun);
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
	export class RemoteBook {
	    driveFileId: string;
	    name: string;
	    size: number;
	    md5Checksum: string;
	    modifiedMs: number;
	    poFileId: string;
	    poTimestampMs: number;
	    poPercent: number;
	    updatedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new RemoteBook(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.driveFileId = source["driveFileId"];
	        this.name = source["name"];
	        this.size = source["size"];
	        this.md5Checksum = source["md5Checksum"];
	        this.modifiedMs = source["modifiedMs"];
	        this.poFileId = source["poFileId"];
	        this.poTimestampMs = source["poTimestampMs"];
	        this.poPercent = source["poPercent"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class SaveMetaTagInput {
	    id: number;
	    name: string;
	    source: string;
	    memberTagIds: number[];
	
	    static createFrom(source: any = {}) {
	        return new SaveMetaTagInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.source = source["source"];
	        this.memberTagIds = source["memberTagIds"];
	    }
	}
	export class SaveReflectionNoteInput {
	    id: number;
	    title: string;
	    body: string;
	    status: string;
	    tags: string[];
	
	    static createFrom(source: any = {}) {
	        return new SaveReflectionNoteInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.body = source["body"];
	        this.status = source["status"];
	        this.tags = source["tags"];
	    }
	}
	export class SearchMatch {
	    chapterIdx: number;
	    chapterTitle: string;
	    charOffset: number;
	    textAnchor: string;
	    snippet: string;
	    matchText: string;
	
	    static createFrom(source: any = {}) {
	        return new SearchMatch(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.chapterIdx = source["chapterIdx"];
	        this.chapterTitle = source["chapterTitle"];
	        this.charOffset = source["charOffset"];
	        this.textAnchor = source["textAnchor"];
	        this.snippet = source["snippet"];
	        this.matchText = source["matchText"];
	    }
	}
	
	
	export class SyncEvent {
	    id: number;
	    level: string;
	    kind: string;
	    bookTitle: string;
	    message: string;
	    createdAt: number;
	
	    static createFrom(source: any = {}) {
	        return new SyncEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.level = source["level"];
	        this.kind = source["kind"];
	        this.bookTitle = source["bookTitle"];
	        this.message = source["message"];
	        this.createdAt = source["createdAt"];
	    }
	}
	export class SyncPreferences {
	    autoSyncOnStartup: boolean;
	    autoSyncOnBookOpen: boolean;
	    autoSyncOnBookClose: boolean;
	    autoDownloadMode: string;
	    autoUploadLocalBooks: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SyncPreferences(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.autoSyncOnStartup = source["autoSyncOnStartup"];
	        this.autoSyncOnBookOpen = source["autoSyncOnBookOpen"];
	        this.autoSyncOnBookClose = source["autoSyncOnBookClose"];
	        this.autoDownloadMode = source["autoDownloadMode"];
	        this.autoUploadLocalBooks = source["autoUploadLocalBooks"];
	    }
	}
	export class SyncQueueItem {
	    id: number;
	    action: string;
	    bookId: number;
	    payloadJson: string;
	    attempts: number;
	    lastError: string;
	    createdAt: number;
	    updatedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new SyncQueueItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.action = source["action"];
	        this.bookId = source["bookId"];
	        this.payloadJson = source["payloadJson"];
	        this.attempts = source["attempts"];
	        this.lastError = source["lastError"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class SyncSummary {
	    downloaded: number;
	    uploaded: number;
	    linked: number;
	    positionsPulled: number;
	    positionsPushed: number;
	    quotesPulled: number;
	    quotesPushed: number;
	    layersPulled: number;
	    layersPushed: number;
	    vocabPulled: number;
	    vocabPushed: number;
	    queueFlushed: number;
	    queueRemaining: number;
	    remoteOnlyCount: number;
	    errors?: string[];
	    finishedAtMs: number;
	
	    static createFrom(source: any = {}) {
	        return new SyncSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.downloaded = source["downloaded"];
	        this.uploaded = source["uploaded"];
	        this.linked = source["linked"];
	        this.positionsPulled = source["positionsPulled"];
	        this.positionsPushed = source["positionsPushed"];
	        this.quotesPulled = source["quotesPulled"];
	        this.quotesPushed = source["quotesPushed"];
	        this.layersPulled = source["layersPulled"];
	        this.layersPushed = source["layersPushed"];
	        this.vocabPulled = source["vocabPulled"];
	        this.vocabPushed = source["vocabPushed"];
	        this.queueFlushed = source["queueFlushed"];
	        this.queueRemaining = source["queueRemaining"];
	        this.remoteOnlyCount = source["remoteOnlyCount"];
	        this.errors = source["errors"];
	        this.finishedAtMs = source["finishedAtMs"];
	    }
	}
	
	export class TextQuoteSelector {
	    prefix: string;
	    anchor: string;
	    suffix: string;
	
	    static createFrom(source: any = {}) {
	        return new TextQuoteSelector(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.prefix = source["prefix"];
	        this.anchor = source["anchor"];
	        this.suffix = source["suffix"];
	    }
	}
	export class UpdateQuoteInput {
	    id: number;
	    role: string;
	    comment: string;
	    status: string;
	    tags: string[];
	
	    static createFrom(source: any = {}) {
	        return new UpdateQuoteInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.role = source["role"];
	        this.comment = source["comment"];
	        this.status = source["status"];
	        this.tags = source["tags"];
	    }
	}
	export class VocabWord {
	    id: number;
	    entityUuid: string;
	    lemma: string;
	    displayText: string;
	    status: string;
	    quietMode: boolean;
	    exposureCount: number;
	    cycleExposures: number;
	    streakWithoutHint: number;
	    hintCount: number;
	    checkPassCount: number;
	    checkFailCount: number;
	    checkSkipCount: number;
	    lastSeenAt: number;
	    lastEventAt: number;
	    lastEventUuid: string;
	    updatedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new VocabWord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.entityUuid = source["entityUuid"];
	        this.lemma = source["lemma"];
	        this.displayText = source["displayText"];
	        this.status = source["status"];
	        this.quietMode = source["quietMode"];
	        this.exposureCount = source["exposureCount"];
	        this.cycleExposures = source["cycleExposures"];
	        this.streakWithoutHint = source["streakWithoutHint"];
	        this.hintCount = source["hintCount"];
	        this.checkPassCount = source["checkPassCount"];
	        this.checkFailCount = source["checkFailCount"];
	        this.checkSkipCount = source["checkSkipCount"];
	        this.lastSeenAt = source["lastSeenAt"];
	        this.lastEventAt = source["lastEventAt"];
	        this.lastEventUuid = source["lastEventUuid"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class WindowState {
	    width: number;
	    height: number;
	    x: number;
	    y: number;
	    hasPosition: boolean;
	    maximised: boolean;
	
	    static createFrom(source: any = {}) {
	        return new WindowState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.width = source["width"];
	        this.height = source["height"];
	        this.x = source["x"];
	        this.y = source["y"];
	        this.hasPosition = source["hasPosition"];
	        this.maximised = source["maximised"];
	    }
	}
	export class WordCheckItem {
	    entryId: string;
	    lemma: string;
	    entityUuid: string;
	    displayText: string;
	    targetText: string;
	    sourceText: string;
	    bookFileHash: string;
	    bookFileMd5: string;
	    ru: string;
	    hint: string;
	    ipa: string;
	    sentence: string;
	    filledSentence: string;
	    maskedSentence: string;
	    distractors: string[];
	    wordOptions: string[];
	    meaningOptions: string[];
	    correctWord: string;
	    correctMeaning: string;
	    word: VocabWord;
	
	    static createFrom(source: any = {}) {
	        return new WordCheckItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.entryId = source["entryId"];
	        this.lemma = source["lemma"];
	        this.entityUuid = source["entityUuid"];
	        this.displayText = source["displayText"];
	        this.targetText = source["targetText"];
	        this.sourceText = source["sourceText"];
	        this.bookFileHash = source["bookFileHash"];
	        this.bookFileMd5 = source["bookFileMd5"];
	        this.ru = source["ru"];
	        this.hint = source["hint"];
	        this.ipa = source["ipa"];
	        this.sentence = source["sentence"];
	        this.filledSentence = source["filledSentence"];
	        this.maskedSentence = source["maskedSentence"];
	        this.distractors = source["distractors"];
	        this.wordOptions = source["wordOptions"];
	        this.meaningOptions = source["meaningOptions"];
	        this.correctWord = source["correctWord"];
	        this.correctMeaning = source["correctMeaning"];
	        this.word = this.convertValues(source["word"], VocabWord);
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
	export class WordCheckBatch {
	    bookId: number;
	    bookFileHash: string;
	    bookFileMd5: string;
	    chapters: number[];
	    items: WordCheckItem[];
	
	    static createFrom(source: any = {}) {
	        return new WordCheckBatch(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.bookId = source["bookId"];
	        this.bookFileHash = source["bookFileHash"];
	        this.bookFileMd5 = source["bookFileMd5"];
	        this.chapters = source["chapters"];
	        this.items = this.convertValues(source["items"], WordCheckItem);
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
	
	export class WordLookupResult {
	    query: string;
	    title: string;
	    description: string;
	    extract: string;
	    type: string;
	    url: string;
	    source: string;
	    cachedAt: string;
	    fromCache: boolean;
	
	    static createFrom(source: any = {}) {
	        return new WordLookupResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.query = source["query"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.extract = source["extract"];
	        this.type = source["type"];
	        this.url = source["url"];
	        this.source = source["source"];
	        this.cachedAt = source["cachedAt"];
	        this.fromCache = source["fromCache"];
	    }
	}

}

export namespace opds {
	
	export class DownloadOption {
	    url: string;
	    mimeType: string;
	    format: string;
	    label: string;
	    length: number;
	    rel: string;
	    supported: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DownloadOption(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.mimeType = source["mimeType"];
	        this.format = source["format"];
	        this.label = source["label"];
	        this.length = source["length"];
	        this.rel = source["rel"];
	        this.supported = source["supported"];
	    }
	}
	export class RelatedLink {
	    title: string;
	    url: string;
	
	    static createFrom(source: any = {}) {
	        return new RelatedLink(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.url = source["url"];
	    }
	}
	export class Entry {
	    id: string;
	    title: string;
	    subtitle?: string;
	    summary: string;
	    updated?: string;
	    published?: string;
	    authors?: string[];
	    authorText: string;
	    categories?: string[];
	    series?: string;
	    seriesIndex?: number;
	    language?: string;
	    publisher?: string;
	    count?: number;
	    coverUrl?: string;
	    thumbnailUrl?: string;
	    navigateUrl?: string;
	    downloads?: DownloadOption[];
	    related?: RelatedLink[];
	
	    static createFrom(source: any = {}) {
	        return new Entry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.subtitle = source["subtitle"];
	        this.summary = source["summary"];
	        this.updated = source["updated"];
	        this.published = source["published"];
	        this.authors = source["authors"];
	        this.authorText = source["authorText"];
	        this.categories = source["categories"];
	        this.series = source["series"];
	        this.seriesIndex = source["seriesIndex"];
	        this.language = source["language"];
	        this.publisher = source["publisher"];
	        this.count = source["count"];
	        this.coverUrl = source["coverUrl"];
	        this.thumbnailUrl = source["thumbnailUrl"];
	        this.navigateUrl = source["navigateUrl"];
	        this.downloads = this.convertValues(source["downloads"], DownloadOption);
	        this.related = this.convertValues(source["related"], RelatedLink);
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
	export class FacetItem {
	    title: string;
	    url: string;
	    active: boolean;
	    count?: number;
	
	    static createFrom(source: any = {}) {
	        return new FacetItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.url = source["url"];
	        this.active = source["active"];
	        this.count = source["count"];
	    }
	}
	export class FacetGroup {
	    title: string;
	    items: FacetItem[];
	
	    static createFrom(source: any = {}) {
	        return new FacetGroup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.items = this.convertValues(source["items"], FacetItem);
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
	
	export class Feed {
	    title: string;
	    subtitle: string;
	    id: string;
	    updated: string;
	    baseUrl: string;
	    selfUrl: string;
	    startUrl: string;
	    upUrl: string;
	    nextUrl: string;
	    prevUrl: string;
	    firstUrl: string;
	    searchUrl: string;
	    openSearchDescUrl: string;
	    canSearch: boolean;
	    totalResults: number;
	    itemsPerPage: number;
	    startIndex: number;
	    facets?: FacetGroup[];
	    sections: Entry[];
	    books: Entry[];
	
	    static createFrom(source: any = {}) {
	        return new Feed(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.subtitle = source["subtitle"];
	        this.id = source["id"];
	        this.updated = source["updated"];
	        this.baseUrl = source["baseUrl"];
	        this.selfUrl = source["selfUrl"];
	        this.startUrl = source["startUrl"];
	        this.upUrl = source["upUrl"];
	        this.nextUrl = source["nextUrl"];
	        this.prevUrl = source["prevUrl"];
	        this.firstUrl = source["firstUrl"];
	        this.searchUrl = source["searchUrl"];
	        this.openSearchDescUrl = source["openSearchDescUrl"];
	        this.canSearch = source["canSearch"];
	        this.totalResults = source["totalResults"];
	        this.itemsPerPage = source["itemsPerPage"];
	        this.startIndex = source["startIndex"];
	        this.facets = this.convertValues(source["facets"], FacetGroup);
	        this.sections = this.convertValues(source["sections"], Entry);
	        this.books = this.convertValues(source["books"], Entry);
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

export namespace profiles {
	
	export class Profile {
	    id: string;
	    name: string;
	    color?: string;
	    createdAtMs: number;
	
	    static createFrom(source: any = {}) {
	        return new Profile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.color = source["color"];
	        this.createdAtMs = source["createdAtMs"];
	    }
	}

}

export namespace sync {
	
	export class PairedDevice {
	    deviceId: string;
	    name: string;
	    pairedAtMs: number;
	
	    static createFrom(source: any = {}) {
	        return new PairedDevice(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.deviceId = source["deviceId"];
	        this.name = source["name"];
	        this.pairedAtMs = source["pairedAtMs"];
	    }
	}
	export class ProbeStep {
	    name: string;
	    ok: boolean;
	    detail?: string;
	
	    static createFrom(source: any = {}) {
	        return new ProbeStep(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.ok = source["ok"];
	        this.detail = source["detail"];
	    }
	}
	export class ProbeResult {
	    ok: boolean;
	    transportId: string;
	    quotaKnown: boolean;
	    usedBytes: number;
	    totalBytes: number;
	    freeBytes: number;
	    steps: ProbeStep[];
	    errorCode?: string;
	    errorMessage?: string;
	
	    static createFrom(source: any = {}) {
	        return new ProbeResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.transportId = source["transportId"];
	        this.quotaKnown = source["quotaKnown"];
	        this.usedBytes = source["usedBytes"];
	        this.totalBytes = source["totalBytes"];
	        this.freeBytes = source["freeBytes"];
	        this.steps = this.convertValues(source["steps"], ProbeStep);
	        this.errorCode = source["errorCode"];
	        this.errorMessage = source["errorMessage"];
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

export namespace yandex {
	
	export class AuthStatus {
	    connected: boolean;
	    hasClientId: boolean;
	    hasClientSecret: boolean;
	    expiresAt?: number;
	    pendingUserCode?: string;
	    pendingVerifyUrl?: string;
	
	    static createFrom(source: any = {}) {
	        return new AuthStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.connected = source["connected"];
	        this.hasClientId = source["hasClientId"];
	        this.hasClientSecret = source["hasClientSecret"];
	        this.expiresAt = source["expiresAt"];
	        this.pendingUserCode = source["pendingUserCode"];
	        this.pendingVerifyUrl = source["pendingVerifyUrl"];
	    }
	}
	export class DeviceCodeResponse {
	    device_code: string;
	    user_code: string;
	    verification_url: string;
	    interval: number;
	    expires_in: number;
	
	    static createFrom(source: any = {}) {
	        return new DeviceCodeResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.device_code = source["device_code"];
	        this.user_code = source["user_code"];
	        this.verification_url = source["verification_url"];
	        this.interval = source["interval"];
	        this.expires_in = source["expires_in"];
	    }
	}

}

