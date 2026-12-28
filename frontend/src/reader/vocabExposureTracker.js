export const MIN_DWELL_TIME_MS = 1500;
export const EXPOSURE_COOLDOWN_MS = 24 * 60 * 60 * 1000;

function makeEventUuid() {
    if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
        return crypto.randomUUID();
    }
    return `ev-${Date.now()}-${Math.random().toString(16).slice(2, 10)}`;
}

/**
 * Hybrid exposure tracker for English-in-Context (ADR-010, TZ v2.0 section 4).
 * Records an `exposure` event only when a rendered entry leaves view after
 * dwellTime >= minDwellMs (1500 ms) and outside the 24h cooldown for (bookFileHash, entryId).
 */
export class VocabExposureTracker {
    constructor({
        bookFileHash = '',
        bookFileMd5 = '',
        minDwellMs = MIN_DWELL_TIME_MS,
        cooldownMs = EXPOSURE_COOLDOWN_MS,
        onFlush = null,
    } = {}) {
        this.bookFileHash = String(bookFileHash || '').trim().toLowerCase();
        this.bookFileMd5 = String(bookFileMd5 || '').trim().toLowerCase();
        this.minDwellMs = Number.isFinite(minDwellMs) && minDwellMs >= 0 ? minDwellMs : MIN_DWELL_TIME_MS;
        this.cooldownMs = Number.isFinite(cooldownMs) && cooldownMs >= 0 ? cooldownMs : EXPOSURE_COOLDOWN_MS;
        this.onFlush = typeof onFlush === 'function' ? onFlush : null;
        this.active = new Map(); // entryId -> { entry, enterTs, hintUsed }
        this.lastRecorded = new Map(); // `${bookFileHash}\0${entryId}` -> timestampMs
    }

    _dedupeKey(entryId) {
        return `${this.bookFileHash}\0${entryId}`;
    }

    _tryEmit(rec, nowMs, emitted) {
        if (!rec || rec.hintUsed) return;
        const entry = rec.entry;
        if (!entry || !entry.entryId || !entry.lemma) return;
        const dwell = nowMs - rec.enterTs;
        if (dwell < this.minDwellMs) return;

        const key = this._dedupeKey(entry.entryId);
        const prevTs = this.lastRecorded.get(key);
        if (prevTs !== undefined && nowMs - prevTs < this.cooldownMs) {
            return;
        }
        this.lastRecorded.set(key, nowMs);
        emitted.push({
            eventUuid: makeEventUuid(),
            lemma: String(entry.lemma).trim().toLowerCase(),
            displayText: String(entry.displayText || entry.targetText || '').trim(),
            bookFileHash: this.bookFileHash,
            bookFileMd5: this.bookFileMd5,
            entryId: String(entry.entryId).trim(),
            type: 'exposure',
            timestampMs: Math.round(nowMs),
        });
    }

    setVisibleEntries(entries, nowMs = Date.now()) {
        const nextMap = new Map();
        for (const entry of entries || []) {
            if (!entry || !entry.entryId) continue;
            if (!nextMap.has(entry.entryId)) {
                nextMap.set(entry.entryId, entry);
            }
        }

        const emitted = [];
        for (const [entryId, rec] of this.active.entries()) {
            if (!nextMap.has(entryId)) {
                this._tryEmit(rec, nowMs, emitted);
                this.active.delete(entryId);
            }
        }

        for (const [entryId, entry] of nextMap.entries()) {
            if (!this.active.has(entryId)) {
                this.active.set(entryId, { entry, enterTs: nowMs, hintUsed: false });
            }
        }

        if (emitted.length > 0 && this.onFlush) {
            this.onFlush(emitted);
        }
        return emitted;
    }

    markHintUsed(entryId) {
        const id = String(entryId || '').trim();
        if (!id) return;
        const rec = this.active.get(id);
        if (rec) {
            rec.hintUsed = true;
        }
    }

    flushAll(nowMs = Date.now()) {
        return this.setVisibleEntries([], nowMs);
    }

    resetActiveOnly() {
        this.active.clear();
    }

    reset() {
        this.active.clear();
        this.lastRecorded.clear();
    }
}
