export const DEFAULT_SETTINGS = {
    backgroundColor: '#FBF8F1',
    textColor: '#24211E',
    backgroundImage: '',
    fontFamily: 'Georgia, serif',
    fontSize: 18,
    lineHeight: 1.65,
    columnWidth: 720,
    readingMode: 'spread', // 'spread' | 'desk' | 'ribbon' (legacy 'scroll' -> 'ribbon')
    readingRuler: false,
};

export const DEFAULT_LANGUAGE_SETTINGS = {
    enabled: true,
    densityPreset: 'base', // 'light' | 'base' | 'dense'
    profile: 'hearing', // 'hearing' | 'deaf'
    checkWindowChapters: 2, // 1..3
    ttsVoiceUri: '', // optional Web Speech API en-* voiceURI
};

export function normalizeLanguageSettings(cfg = {}) {
    const densityPreset =
        cfg.densityPreset === 'light' || cfg.densityPreset === 'dense' ? cfg.densityPreset : 'base';
    const profile = cfg.profile === 'deaf' ? 'deaf' : 'hearing';
    const rawWin = Number(cfg.checkWindowChapters);
    const checkWindowChapters = Number.isFinite(rawWin) && rawWin >= 1 && rawWin <= 3 ? Math.round(rawWin) : 2;
    const ttsVoiceUri = typeof cfg.ttsVoiceUri === 'string' ? cfg.ttsVoiceUri.trim() : '';
    return {
        enabled: cfg.enabled !== false,
        densityPreset,
        profile,
        checkWindowChapters,
        ttsVoiceUri,
    };
}

export function normalizeReadingMode(mode) {
    if (mode === 'spread' || mode === 'desk' || mode === 'ribbon') {
        return mode;
    }
    if (mode === 'scroll') {
        return 'ribbon';
    }
    return 'spread';
}

export const SYSTEM_FONTS = [
    { label: 'Georgia (с засечками)', value: 'Georgia, serif' },
    { label: 'Palatino Linotype', value: '"Palatino Linotype", "Book Antiqua", Palatino, serif' },
    { label: 'Times New Roman', value: '"Times New Roman", Times, serif' },
    { label: 'Segoe UI (без засечек)', value: '"Segoe UI", system-ui, sans-serif' },
    { label: 'Arial / Helvetica', value: 'Arial, Helvetica, sans-serif' },
    { label: 'Consolas (моноширинный)', value: 'Consolas, "Courier New", monospace' },
];

function loadSidebarMode() {
    try {
        const val = localStorage.getItem('myrreader_sidebar_mode');
        return val === 'tree' ? 'tree' : 'corner';
    } catch (_) {
        return 'corner';
    }
}

function loadSidebarVisible() {
    try {
        return localStorage.getItem('myrreader_sidebar_visible') !== 'false';
    } catch (_) {
        return true;
    }
}

function loadLibraryCaptionFormat() {
    try {
        const val = localStorage.getItem('myrreader_library_caption_format');
        return val === 'suffix' ? 'suffix' : 'prefix';
    } catch (_) {
        return 'prefix';
    }
}

function loadLibrarySort() {
    try {
        const val = localStorage.getItem('myrreader_library_sort');
        return val === 'series' ? 'series' : 'author';
    } catch (_) {
        return 'author';
    }
}

function loadATSidebarOpen() {
    try {
        return localStorage.getItem('myrreader_at_sidebar_open') !== 'false';
    } catch (_) {
        return true;
    }
}

function loadATCategory() {
    try {
        const val = localStorage.getItem('myrreader_at_category');
        return val === 'bestsellers' ? 'bestsellers' : 'popular';
    } catch (_) {
        return 'popular';
    }
}

export const state = {
    view: 'library', // 'library' | 'reader'
    profiles: [], // profiles.Profile[]
    activeProfile: null, // profiles.Profile | null
    books: [],
    searchQuery: '',
    sidebarVisible: loadSidebarVisible(),
    sidebarMode: loadSidebarMode(), // 'corner' | 'tree'
    syncOverlayMinimized: false,
    libraryCaptionFormat: loadLibraryCaptionFormat(), // 'prefix' | 'suffix'
    librarySort: loadLibrarySort(), // 'author' | 'series'
    librarySeriesFilter: '', // '' = all, '__none__' = without series, or normalized seriesKey
    libraryAuthorFilter: '', // '' = all, or canonical authorKey
    tagNavScope: 'all', // 'all' | 'selected'
    tagNavMatchMode: 'all', // 'all' (AND faceted narrowing) | 'any' (OR)
    selectedTagKeys: new Set(), // canonical tag keys included
    excludedTagKeys: new Set(), // canonical tag keys excluded
    expandedTagGroups: new Set(), // groups expanded beyond compact limit
    expandedAuthors: new Set(),
    activeTreeKey: '',
    currentBook: null, // BookManifest { book, toc, chapters, totalChars }
    pendingReaderTarget: null, // Quote / Bookmark / TagAnchor jump payload when opening from Cardfile
    settings: { ...DEFAULT_SETTINGS },
    languageSettings: { ...DEFAULT_LANGUAGE_SETTINGS },
    bookLayers: {}, // bookId -> BookLayer
    presets: [], // Preset[]
    customFonts: [], // FontInfo[]
    gdriveStatus: null, // gdrive.SyncStatus
    syncProfile: null, // SyncProfileView
    remoteBooks: [], // RemoteBook[]
    libraryScope: 'all', // 'all' | 'local' | 'remote'
    syncBanner: null, // SyncProgressEvent | null
    syncEvents: [], // SyncEvent[]
    syncQueue: [], // SyncQueueItem[]
    syncPrefs: {
        autoSyncOnStartup: true,
        autoSyncOnBookOpen: true,
        autoSyncOnBookClose: true,
        autoDownloadMode: 'po_only',
        autoUploadLocalBooks: true,
    },
    syncModalOpen: false,
    opdsCatalogs: [], // OPDSCatalog[]
    activeSourceType: 'library', // 'library' | 'opds' | 'cardfile' | 'recent'
    activeOpdsCatalogId: 0,
    cardfile: {
        tab: 'inbox', // 'inbox' | 'tags' | 'anchors' | 'archive' | 'reflection'
        loading: false,
        loaded: false,
        quotes: [],
        tags: [],
        metaTags: [],
        bookmarks: [],
        notes: [],
        inboxTag: '', // '' or normalizedName (filter inside Inbox tab)
        selectedTag: '', // normalizedName or '__all__' (Solitaire tab)
        selectedMetaTagId: 0, // >0 when viewing a Layer 2 umbrella meta-tag
        roleFilter: '', // '' | 'yellow' | 'green' | 'red'
        tagsStatusFilter: '', // '' | 'inbox' | 'processed' | 'repository' | 'archive'
        bookFilter: 0, // 0 = all books, or bookId (number) or 'md5:...' string
        anchorsSubFilter: 'all', // 'all' | 'bookmarks' | 'tag_anchors'
        archiveSubFilter: 'all', // 'all' | 'repository' | 'archive'
        expandedContexts: new Set(),
        reflection: {
            running: false,
            progress: null,
            buttonState: null,
            llmSettings: {
                enabled: true,
                baseUrl: 'http://127.0.0.1:1234/v1',
                model: '',
                timeoutSeconds: 25,
            },
            latestRun: null,
            history: [],
            editingClusterId: 0,
            mergeMode: false,
            mergeSelectedIds: new Set(),
            expandedClusterIds: new Set(),
            singletonsOpen: false,
        },
    },
    opds: {
        catalogId: 0,
        loading: false,
        loadingHint: '',
        error: '',
        feed: null,
        breadcrumbs: [], // [{ title, url }]
        history: [], // [{ feed, breadcrumbs, searchQuery }]
        searchQuery: '',
        downloadingKeys: new Set(),
    },
    authorToday: {
        open: loadATSidebarOpen(),
        category: loadATCategory(), // 'popular' | 'bestsellers'
        page: 1,
        loading: false,
        error: '',
        items: [],
        isLastPage: false,
        totalCount: 0,
        loadedKey: '',
    },
    tocOpen: false,
    settingsOpen: false,
    searchOpen: false,
    bookmarksOpen: false,
    zenMode: false,
    isFullscreen: false,
};
