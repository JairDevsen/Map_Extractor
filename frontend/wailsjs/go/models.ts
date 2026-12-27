export namespace app {
	
	export interface Bootstrap {
	    version: string;
	    os: string;
	    dataDir: string;
	    settings: config.Settings;
	    columns: exporter.Column[];
	    progress: worker.Progress;
	    niches: domain.Niche[];
	    nicheSets: domain.NicheSet[];
	}
	export interface ExportRequest {
	    name: string;
	    dir: string;
	    format: string;
	    columns: string[];
	    filter: domain.LeadFilter;
	}
	export interface ImportResult {
	    added: number;
	    merged: number;
	    chosen: boolean;
	}
	export interface RegionPlan {
	    areaKm2: number;
	    cells: geo.Cell[];
	}
	export interface PlanPreview {
	    regions: RegionPlan[];
	    terms: string[];
	    searches: number;
	    searchMinutes: number;
	    secondsPerCompany: number;
	    problem: string;
	}
	
	export interface ValidationRequest {
	    name: string;
	    minFollowers: number;
	    filter: domain.LeadFilter;
	}

}

export namespace browser {
	
	export interface Found {
	    name: string;
	    path: string;
	}

}

export namespace config {
	
	export interface Settings {
	    theme: string;
	    pageSize: number;
	    workers: number;
	    maxActiveExtractions: number;
	    headless: boolean;
	    browserPath: string;
	    delayMinMs: number;
	    delayMaxMs: number;
	    regionCooldownSec: number;
	    navTimeoutSec: number;
	    siteTimeoutSec: number;
	    maxRetries: number;
	    maxSubdivisions: number;
	    siteBrowserScan: boolean;
	    resumeOnStart: boolean;
	    defaultDensity: string;
	    defaultRadiusKm: number;
	    defaultMaxPerQuery: number;
	    validatorEnabled: boolean;
	    minFollowers: number;
	    validatorDelaySec: number;
	    reuseDays: number;
	    exportDir: string;
	    exportFormat: string;
	    csvDelimiter: string;
	    csvBom: boolean;
	    exportCols: string[];
	    geocoderProvider: string;
	    geocoderUrl: string;
	    tileUrl: string;
	    tileAttribution: string;
	}

}

export namespace domain {
	
	export interface Counters {
	    found: number;
	    processed: number;
	    newLeads: number;
	    approved: number;
	    discarded: number;
	    duplicates: number;
	    outOfArea: number;
	    errors: number;
	}
	export interface Criteria {
	    phone: string;
	    website: string;
	    instagram: string;
	    address: string;
	}
	export interface DayCount {
	    day: string;
	    leads: number;
	    approved: number;
	}
	export interface NamedCount {
	    name: string;
	    count: number;
	}
	export interface Dashboard {
	    found: number;
	    processed: number;
	    leads: number;
	    approved: number;
	    discarded: number;
	    duplicates: number;
	    withPhone: number;
	    withWebsite: number;
	    withInstagram: number;
	    withAddress: number;
	    potential: number;
	    running: number;
	    queued: number;
	    paused: number;
	    pendingReview: number;
	    byNiche: NamedCount[];
	    byCity: NamedCount[];
	    byStatus: NamedCount[];
	    evolution: DayCount[];
	}
	
	export interface Lead {
	    id: number;
	    name: string;
	    phone: string;
	    address: string;
	    city: string;
	    state: string;
	    region: string;
	    niche: string;
	    category: string;
	    website: string;
	    instagram: string;
	    followers: number;
	    instaStatus: string;
	    instaChecked: number;
	    placeId: string;
	    mapsUrl: string;
	    lat: number;
	    lng: number;
	    hasGeo: boolean;
	    status: string;
	    notes: string;
	    tags: string[];
	    approved: boolean;
	    discardReason: string;
	    collectedAt: number;
	    updatedAt: number;
	}
	export interface DuplicatePair {
	    id: number;
	    a: Lead;
	    b: Lead;
	    reason: string;
	    createdAt: number;
	}
	export interface ExportRecord {
	    id: number;
	    path: string;
	    format: string;
	    rows: number;
	    createdAt: number;
	}
	export interface Niche {
	    id: number;
	    name: string;
	    keywords: string[];
	    custom: boolean;
	}
	export interface Region {
	    name: string;
	    city: string;
	    state: string;
	    country: string;
	    lat: number;
	    lng: number;
	    radiusKm: number;
	}
	export interface ExtractionConfig {
	    name: string;
	    regions: Region[];
	    niches: Niche[];
	    excludeKeywords: string[];
	    criteria: Criteria;
	    density: string;
	    maxPerSearch: number;
	    searchWebsites: boolean;
	    autoValidate: boolean;
	    minFollowers: number;
	}
	export interface Extraction {
	    id: number;
	    name: string;
	    status: string;
	    reason: string;
	    config: ExtractionConfig;
	    counters: Counters;
	    tasksTotal: number;
	    tasksDone: number;
	    tasksError: number;
	    progress: number;
	    elapsedMs: number;
	    createdAt: number;
	    startedAt: number;
	    finishedAt: number;
	}
	
	
	export interface LeadSource {
	    extractionId: number;
	    extractionName: string;
	    niche: string;
	    region: string;
	    approved: boolean;
	    reason: string;
	    foundAt: number;
	}
	export interface LeadDetail {
	    lead: Lead;
	    sources: LeadSource[];
	}
	export interface LeadFacets {
	    niches: string[];
	    cities: string[];
	    regions: string[];
	    tags: string[];
	}
	export interface LeadFilter {
	    search: string;
	    ids: number[];
	    extractionId: number;
	    validationId: number;
	    niches: string[];
	    cities: string[];
	    regions: string[];
	    statuses: string[];
	    tags: string[];
	    phone: string;
	    website: string;
	    instagram: string;
	    address: string;
	    minFollowers: number;
	    maxFollowers: number;
	    instaStatus: string;
	    approval: string;
	    duplicates: string;
	    sortBy: string;
	    sortDesc: boolean;
	    page: number;
	    pageSize: number;
	}
	export interface LeadPage {
	    items: Lead[];
	    total: number;
	    page: number;
	}
	
	export interface LogEntry {
	    id: number;
	    extractionId: number;
	    taskId: number;
	    level: string;
	    message: string;
	    at: number;
	}
	
	
	export interface NicheSet {
	    id: number;
	    name: string;
	    niches: Niche[];
	}
	
	export interface Task {
	    id: number;
	    extractionId: number;
	    niche: string;
	    term: string;
	    regionIndex: number;
	    regionName: string;
	    lat: number;
	    lng: number;
	    cellKm: number;
	    depth: number;
	    status: string;
	    attempts: number;
	    listed: boolean;
	    error: string;
	    counters: Counters;
	    startedAt: number;
	    finishedAt: number;
	}
	export interface ValidationItem {
	    leadId: number;
	    name: string;
	    instagram: string;
	    followers: number;
	    status: string;
	    message: string;
	}
	export interface ValidationRun {
	    id: number;
	    name: string;
	    status: string;
	    reason: string;
	    minFollowers: number;
	    total: number;
	    analyzed: number;
	    approved: number;
	    rejected: number;
	    unavailable: number;
	    createdAt: number;
	    finishedAt: number;
	}

}

export namespace exporter {
	
	export interface Column {
	    key: string;
	    label: string;
	    header: string;
	}

}

export namespace geo {
	
	export interface Cell {
	    lat: number;
	    lng: number;
	    radiusKm: number;
	}

}

export namespace geocode {
	
	export interface Place {
	    label: string;
	    city: string;
	    state: string;
	    country: string;
	    lat: number;
	    lng: number;
	    source: string;
	}

}

export namespace worker {
	
	export interface WorkerState {
	    id: number;
	    state: string;
	    extractionId: number;
	    niche: string;
	    term: string;
	    region: string;
	    company: string;
	    attempt: number;
	}
	export interface Progress {
	    extractions: domain.Extraction[];
	    workers: WorkerState[];
	}

}

