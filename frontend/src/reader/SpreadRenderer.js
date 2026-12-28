import { drawSceneBackground } from './theme.js';
import { SelectionController } from './SelectionHelper.js';

const COVER_PAD = 14;
const EDGE_THICK = 10;
const NUM_FLIP_STRIPS = 28;
const FLIP_SPEED = 4.5; // ~222 ms per flip

export class SpreadRenderer {
    constructor() {
        this.canvas = null;
        this.ctx = null;
        this.paginator = null;
        this.theme = null;
        this.callbacks = {};
        this.width = 0;
        this.height = 0;
        this.dpr = 1;
        this.pageW = 420;
        this.pageH = 600;
        this.spreadIdx = 0;

        this.hoverSide = null; // 'left' | 'right' | null
        this.hoverCurl = 0;
        this.hoverCornerY = 1; // 0..1 normalized Y

        this.flip = {
            active: false,
            dir: 1, // +1 next, -1 prev
            progress: 0,
            target: 0,
            dragging: false,
            fromSpread: 0,
            toSpread: 0,
            startX: 0,
            startY: 0,
            moved: false,
            lastX: 0,
            vx: 0,
        };

        this._lastWheelAt = 0;
        this._dirty = true;
        this.sel = new SelectionController();
        this._hadSelectionOnDown = false;
        this._flipBgCanvas = null;
        this._flipBgKey = null;
        this._prewarmTimer = null;
    }

    mount(canvas, paginator, theme, callbacks = {}) {
        this.canvas = canvas;
        this.ctx = canvas.getContext('2d');
        this.paginator = paginator;
        this.theme = theme;
        this.callbacks = callbacks;
        this._flipBgKey = null;
        this._dirty = true;
        this._schedulePrewarm();
    }

    setTheme(theme) {
        this.theme = theme;
        this._flipBgKey = null;
        this._dirty = true;
    }

    onResize(width, height, dpr) {
        this.width = width;
        this.height = height;
        this.dpr = dpr || 1;
        this._flipBgKey = null;
        this._dirty = true;
    }

    getPageLayout(width, height, settings = {}) {
        const marginY = 18;
        const maxPageH = Math.max(360, Math.floor(height - (COVER_PAD + marginY) * 2));
        const idealPageW = Math.round(maxPageH * 0.72);
        const maxPageW = Math.max(260, Math.floor((width - 56 - (COVER_PAD + EDGE_THICK) * 2) / 2));

        let pageW;
        let pageH;
        if (idealPageW <= maxPageW) {
            pageW = idealPageW;
            pageH = maxPageH;
        } else {
            pageW = maxPageW;
            pageH = Math.min(maxPageH, Math.round(pageW / 0.66));
        }

        this.pageW = pageW;
        this.pageH = pageH;

        return {
            pageW,
            pageH,
            paddingTop: 46,
            paddingBottom: 40,
            paddingX: Math.max(28, Math.round(pageW * 0.085)),
            showHeader: true,
            showFooter: true,
        };
    }

    _totalSpreads() {
        const count = this.paginator ? this.paginator.getPageCount() : 1;
        return Math.max(1, Math.ceil(count / 2));
    }

    getCurrentPageIndex() {
        return this.spreadIdx * 2;
    }

    getVisiblePageIndices() {
        const count = this.paginator ? this.paginator.getPageCount() : 0;
        const left = this.spreadIdx * 2;
        const out = [];
        if (left >= 0 && left < count) out.push(left);
        if (left + 1 >= 0 && left + 1 < count) out.push(left + 1);
        return out;
    }

    getStatusLabel() {
        const totalPages = this.paginator ? this.paginator.getPageCount() : 1;
        const left = this.spreadIdx * 2 + 1;
        const right = Math.min(totalPages, left + 1);
        const label = left === right ? `${left}` : `${left}–${right}`;
        return `Разворот ${label} / ${totalPages}`;
    }

    clearSelection() {
        if (this.sel.clearSelection()) {
            this._dirty = true;
        }
    }

    flashRange(startChar, endChar) {
        this.sel.triggerFlash(startChar, endChar);
        this._dirty = true;
    }

    goToPage(pageIndex) {
        const totalSpreads = this._totalSpreads();
        const nextSpread = Math.max(0, Math.min(totalSpreads - 1, Math.floor((pageIndex || 0) / 2)));
        this.flip.active = false;
        this.flip.dragging = false;
        this._flipBgKey = null;
        if (this.sel.clearSelection()) {
            this.callbacks.onSelectionClear?.();
        }
        this.spreadIdx = nextSpread;
        this._dirty = true;
        this._schedulePrewarm();
    }

    _finishActiveFlipImmediately() {
        if (!this.flip.active) return;
        if (this.flip.target === 1 && this.flip.toSpread !== this.spreadIdx) {
            this.spreadIdx = this.flip.toSpread;
            if (typeof this.callbacks.onPageChange === 'function') {
                this.callbacks.onPageChange(this.getCurrentPageIndex());
            }
        }
        this.flip.active = false;
        this.flip.dragging = false;
        this._flipBgKey = null;
    }

    nextPage() {
        if (this.flip.active && this.flip.dragging) return;
        if (this.flip.active && !this.flip.dragging) {
            this._finishActiveFlipImmediately();
        }
        const totalSpreads = this._totalSpreads();
        if (this.spreadIdx >= totalSpreads - 1) {
            if (typeof this.callbacks.onChapterEdge === 'function') {
                this.callbacks.onChapterEdge(1);
            }
            return;
        }
        if (this.sel.clearSelection()) {
            this.callbacks.onSelectionClear?.();
        }
        this._startAnimatedFlip(1, this.spreadIdx, this.spreadIdx + 1);
    }

    prevPage() {
        if (this.flip.active && this.flip.dragging) return;
        if (this.flip.active && !this.flip.dragging) {
            this._finishActiveFlipImmediately();
        }
        if (this.spreadIdx <= 0) {
            if (typeof this.callbacks.onChapterEdge === 'function') {
                this.callbacks.onChapterEdge(-1);
            }
            return;
        }
        if (this.sel.clearSelection()) {
            this.callbacks.onSelectionClear?.();
        }
        this._startAnimatedFlip(-1, this.spreadIdx, this.spreadIdx - 1);
    }

    _startAnimatedFlip(dir, fromSpread, toSpread, initialProgress = 0.02) {
        this._flipBgKey = null;
        this.flip = {
            active: true,
            dir,
            progress: initialProgress,
            target: 1,
            dragging: false,
            fromSpread,
            toSpread,
            startX: 0,
            startY: 0,
            moved: false,
            lastX: 0,
            vx: 0,
        };
        this._dirty = true;
    }

    _bookBounds() {
        const bookW = this.pageW * 2;
        const bookH = this.pageH;
        const left = Math.round((this.width - bookW) / 2);
        const top = Math.round((this.height - bookH) / 2);
        return {
            left,
            top,
            right: left + bookW,
            bottom: top + bookH,
            centerX: left + this.pageW,
            bookW,
            bookH,
        };
    }

    _canvasCoords(e) {
        const rect = this.canvas.getBoundingClientRect();
        return {
            x: e.clientX - rect.left,
            y: e.clientY - rect.top,
        };
    }

    _pageSlots(b) {
        return [
            { pageIdx: this.spreadIdx * 2, x: b.left, y: b.top },
            { pageIdx: this.spreadIdx * 2 + 1, x: b.centerX, y: b.top },
        ];
    }

    _resolveSlotAt(x, y, b) {
        if (x >= b.left && x < b.centerX && y >= b.top && y <= b.bottom) {
            return { pageIdx: this.spreadIdx * 2, ox: b.left, oy: b.top };
        }
        if (x >= b.centerX && x <= b.right && y >= b.top && y <= b.bottom) {
            return { pageIdx: this.spreadIdx * 2 + 1, ox: b.centerX, oy: b.top };
        }
        return null;
    }

    _resolveCharAt(x, y, b) {
        if (!this.paginator) return null;
        const isLeft = x < b.centerX;
        const pageIdx = isLeft ? this.spreadIdx * 2 : this.spreadIdx * 2 + 1;
        const ox = isLeft ? b.left : b.centerX;
        const hit = this.paginator.hitTestPosition(pageIdx, x - ox, y - b.top);
        return hit ? hit.charOffset : null;
    }

    onPointerDown(e) {
        if (e.pointerType !== 'touch' && e.button !== 0) return;
        const { x, y } = this._canvasCoords(e);
        const b = this._bookBounds();
        this._hadSelectionOnDown = false;

        if (x < b.left - COVER_PAD || x > b.right + COVER_PAD || y < b.top - COVER_PAD || y > b.bottom + COVER_PAD) {
            return;
        }

        if (e.pointerType === 'touch' && this.sel.hasSelection() && this.paginator) {
            const handleHit = this.sel.hitTestTouchHandle(
                this.paginator,
                this._pageSlots(b),
                x,
                y,
                this.height
            );
            if (handleHit && this.sel.startHandleDrag(handleHit)) {
                this.flip.dragging = false;
                this._dirty = true;
                return;
            }
            this._hadSelectionOnDown = true;
        }

        const isRight = x >= b.centerX;
        const dir = isRight ? 1 : -1;
        const totalSpreads = this._totalSpreads();
        const canFlip = dir === 1 ? this.spreadIdx < totalSpreads - 1 : this.spreadIdx > 0;

        this.flip.startX = x;
        this.flip.startY = y;
        this.flip.lastX = x;
        this.flip.vx = 0;
        this.flip.moved = false;

        if (e.pointerType === 'touch') {
            if (canFlip) {
                this.flip.active = true;
                this.flip.dragging = true;
                this.flip.dir = dir;
                this.flip.fromSpread = this.spreadIdx;
                this.flip.toSpread = this.spreadIdx + dir;
                this.flip.progress = 0.01;
                this.flip.target = 0;
            }
            if (!this._hadSelectionOnDown && this.paginator) {
                this.sel.startTouchLongPress(x, y, (sx, sy) => {
                    if (this.flip.moved || !this.paginator) return;
                    const slot = this._resolveSlotAt(sx, sy, b);
                    if (!slot) return;
                    const fn = this.paginator.hitTestFootnote(slot.pageIdx, sx - slot.ox, sy - slot.oy);
                    if (fn) return;
                    const word = this.paginator.hitTestWord(slot.pageIdx, sx - slot.ox, sy - slot.oy);
                    if (!word) return;
                    if (this.sel.activateWordTouch(word)) {
                        this.flip.dragging = false;
                        this.flip.active = false;
                        this.flip.moved = false;
                        this._dirty = true;
                        this.callbacks.onSelectionHaptic?.();
                        this.callbacks.onNeedRender?.();
                    }
                });
            }
            return;
        }

        // Start edge-flip drag only near outer margins for mouse
        if (canFlip && (x > b.right - 46 || x < b.left + 46)) {
            if (this.sel.clearSelection()) {
                this.callbacks.onSelectionClear?.();
            }
            this.flip.active = true;
            this.flip.dragging = true;
            this.flip.dir = dir;
            this.flip.fromSpread = this.spreadIdx;
            this.flip.toSpread = this.spreadIdx + dir;
            this.flip.progress = 0.03;
            this.flip.target = 0;
            this._dirty = true;
            return;
        }

        const slot = this._resolveSlotAt(x, y, b);
        if (slot && this.paginator) {
            const fn = this.paginator.hitTestFootnote(slot.pageIdx, x - slot.ox, y - slot.oy);
            if (!fn) {
                const hit = this.paginator.hitTestPosition(slot.pageIdx, x - slot.ox, y - slot.oy);
                if (hit && hit.exact) {
                    this.sel.startPending(hit.charOffset, x, y);
                }
            }
        }
    }

    onPointerMove(e) {
        const { x, y } = this._canvasCoords(e);
        const b = this._bookBounds();

        if (this.sel.isTouchActive()) {
            if (this.sel.updateTouchDrag(x, y, (px, py) => this._resolveCharAt(px, py, b))) {
                this._dirty = true;
            }
            return;
        }

        if (this.sel.hasTouchPending() && this.sel.hasMovedBeyondTouchSlop(x, y)) {
            this.sel.cancelTouchLongPress();
        }

        if (this.flip.dragging) {
            const dx = x - this.flip.startX;
            if (Math.abs(dx) > 6) {
                this.flip.moved = true;
                this.sel.cancelTouchLongPress();
                if (this._hadSelectionOnDown) {
                    this._hadSelectionOnDown = false;
                    if (this.sel.clearSelection()) {
                        this.callbacks.onSelectionClear?.();
                    }
                }
            }
            this.flip.vx = x - this.flip.lastX;
            this.flip.lastX = x;

            if (this.flip.dir === 1) {
                const raw = (b.right - x) / Math.max(120, this.pageW * 1.65);
                this.flip.progress = Math.max(0.01, Math.min(0.99, raw));
            } else {
                const raw = (x - b.left) / Math.max(120, this.pageW * 1.65);
                this.flip.progress = Math.max(0.01, Math.min(0.99, raw));
            }
            this._dirty = true;
            return;
        }

        if (this.sel.hasPending() || this.sel.isDragging()) {
            const updated = this.sel.updateDrag(x, y, (px, py) => this._resolveCharAt(px, py, b));
            if (updated) {
                this.hoverSide = null;
                this.canvas.style.cursor = 'text';
                this._dirty = true;
                return;
            }
        }

        // Hover corner curl detection
        const inVert = y >= b.top && y <= b.bottom;
        const nearRight = inVert && x >= b.right - 48 && x <= b.right + 16;
        const nearLeft = inVert && x >= b.left - 16 && x <= b.left + 48;

        if (nearRight && this.spreadIdx < this._totalSpreads() - 1) {
            this.hoverSide = 'right';
            this.hoverCornerY = Math.max(0, Math.min(1, (y - b.top) / this.pageH));
            this.canvas.style.cursor = 'pointer';
        } else if (nearLeft && this.spreadIdx > 0) {
            this.hoverSide = 'left';
            this.hoverCornerY = Math.max(0, Math.min(1, (y - b.top) / this.pageH));
            this.canvas.style.cursor = 'pointer';
        } else {
            this.hoverSide = null;
            const fn = this._hitTestFootnoteAt(x, y, b);
            const ann = fn ? null : this._hitTestAnnotationAt(x, y, b);
            const vocab = fn || ann ? null : this._hitTestVocabAt(x, y, b);
            if (fn || ann || vocab) {
                this.canvas.style.cursor = 'pointer';
            } else {
                const slot = this._resolveSlotAt(x, y, b);
                const hit = slot && this.paginator ? this.paginator.hitTestPosition(slot.pageIdx, x - slot.ox, y - slot.oy) : null;
                this.canvas.style.cursor = hit && hit.exact ? 'text' : 'default';
            }
        }
    }

    onPointerCancel() {
        this.sel.cancelTouchLongPress();
        this._hadSelectionOnDown = false;
        if (this.sel.isTouchActive()) {
            const b = this._bookBounds();
            const res = this.sel.finishTouchSelection(this.paginator, this._pageSlots(b), this.canvas);
            this._dirty = true;
            if (res.payload) {
                this.callbacks.onSelectionComplete?.(res.payload);
            } else {
                this.callbacks.onSelectionClear?.();
            }
            return;
        }
        if (this.flip.dragging) {
            this.flip.dragging = false;
            this.flip.target = 0;
            this._dirty = true;
        }
    }

    onPointerUp(e) {
        const { x, y } = this._canvasCoords(e);
        const b = this._bookBounds();
        this.sel.cancelTouchLongPress();

        if (this.sel.isTouchActive()) {
            const res = this.sel.finishTouchSelection(this.paginator, this._pageSlots(b), this.canvas);
            this._dirty = true;
            if (res.payload) {
                this.callbacks.onSelectionComplete?.(res.payload);
            } else {
                this.callbacks.onSelectionClear?.();
            }
            return;
        }

        if (this.sel.isDragging()) {
            const res = this.sel.finishDrag(this.paginator, this._pageSlots(b), this.canvas);
            this._dirty = true;
            if (res.payload) {
                this.callbacks.onSelectionComplete?.(res.payload);
            } else {
                this.callbacks.onSelectionClear?.();
            }
            return;
        }
        this.sel.pending = null;
        this._hadSelectionOnDown = false;

        if (this.flip.dragging) {
            this.flip.dragging = false;
            if (!this.flip.moved && Math.abs(x - this.flip.startX) < 6) {
                // Treat as click
                this.flip.active = false;
                this._handleClick(x, y, e.clientX, e.clientY, b);
                return;
            }
            const fastSwipe = this.flip.dir === 1 ? this.flip.vx < -4 : this.flip.vx > 4;
            this.flip.target = this.flip.progress > 0.32 || fastSwipe ? 1 : 0;
            this._dirty = true;
            return;
        }

        if (Math.abs(x - (this.flip.startX || x)) < 8 && Math.abs(y - (this.flip.startY || y)) < 8) {
            this._handleClick(x, y, e.clientX, e.clientY, b);
        }
    }

    onDoubleClick(e) {
        const { x, y } = this._canvasCoords(e);
        const b = this._bookBounds();
        const slot = this._resolveSlotAt(x, y, b);
        if (!slot || !this.paginator) return;
        const word = this.paginator.hitTestWord(slot.pageIdx, x - slot.ox, y - slot.oy);
        if (!word) return;
        const payload = this.sel.selectRange(this.paginator, word.startChar, word.endChar, this._pageSlots(b), this.canvas);
        this._dirty = true;
        if (payload) {
            this.callbacks.onSelectionComplete?.(payload);
        }
    }

    onPointerLeave() {
        this.hoverSide = null;
        if (this.sel.isDragging()) {
            const b = this._bookBounds();
            const res = this.sel.finishDrag(this.paginator, this._pageSlots(b), this.canvas);
            this._dirty = true;
            if (res.payload) {
                this.callbacks.onSelectionComplete?.(res.payload);
            }
        }
        this.sel.pending = null;
        if (this.flip.dragging) {
            this.flip.dragging = false;
            this.flip.target = this.flip.progress > 0.38 ? 1 : 0;
        }
    }

    _hitTestFootnoteAt(x, y, b) {
        if (!this.paginator) return null;
        if (x >= b.left && x < b.centerX && y >= b.top && y <= b.bottom) {
            return this.paginator.hitTestFootnote(this.spreadIdx * 2, x - b.left, y - b.top);
        }
        if (x >= b.centerX && x <= b.right && y >= b.top && y <= b.bottom) {
            return this.paginator.hitTestFootnote(this.spreadIdx * 2 + 1, x - b.centerX, y - b.top);
        }
        return null;
    }

    _hitTestAnnotationAt(x, y, b) {
        if (!this.paginator) return null;
        const slot = this._resolveSlotAt(x, y, b);
        if (!slot) return null;
        return this.paginator.hitTestAnnotation(slot.pageIdx, x - slot.ox, y - slot.oy);
    }

    _hitTestVocabAt(x, y, b) {
        if (!this.paginator || typeof this.paginator.hitTestVocab !== 'function') return null;
        const slot = this._resolveSlotAt(x, y, b);
        if (!slot) return null;
        return this.paginator.hitTestVocab(slot.pageIdx, x - slot.ox, y - slot.oy);
    }

    _handleClick(x, y, clientX, clientY, b) {
        if (x < b.left - COVER_PAD || x > b.right + COVER_PAD || y < b.top - COVER_PAD || y > b.bottom + COVER_PAD) {
            if (this.sel.clearSelection()) {
                this._dirty = true;
                this.callbacks.onSelectionClear?.();
            }
            return;
        }
        if (this.sel.clearSelection()) {
            this._dirty = true;
            this.callbacks.onSelectionClear?.();
            return;
        }
        const fn = this._hitTestFootnoteAt(x, y, b);
        if (fn && typeof this.callbacks.onFootnoteClick === 'function') {
            this.callbacks.onFootnoteClick(fn.noteId, clientX, clientY);
            return;
        }
        const ann = this._hitTestAnnotationAt(x, y, b);
        if (ann && typeof this.callbacks.onAnnotationClick === 'function') {
            this.callbacks.onAnnotationClick(ann, clientX, clientY);
            return;
        }
        const vocab = this._hitTestVocabAt(x, y, b);
        if (vocab && typeof this.callbacks.onVocabClick === 'function') {
            this.callbacks.onVocabClick(vocab, clientX, clientY);
            return;
        }
        if (x >= b.centerX) {
            this.nextPage();
        } else {
            this.prevPage();
        }
    }

    onWheel(e) {
        e.preventDefault();
        const now = performance.now();
        if (now - this._lastWheelAt < 180) return;
        const delta = Math.abs(e.deltaY) >= Math.abs(e.deltaX) ? e.deltaY : e.deltaX;
        if (Math.abs(delta) < 6) return;
        this._lastWheelAt = now;
        if (delta > 0) this.nextPage();
        else this.prevPage();
    }

    render(dt) {
        if (!this.ctx || !this.paginator || !this.theme || this.width <= 0 || this.height <= 0) return;

        // Animate hover curl
        const targetCurl = this.hoverSide && !this.flip.active ? 0.052 : 0;
        if (Math.abs(this.hoverCurl - targetCurl) > 0.0005) {
            this.hoverCurl += (targetCurl - this.hoverCurl) * Math.min(1, dt * 12);
            this._dirty = true;
        } else {
            this.hoverCurl = targetCurl;
        }

        // Animate page flip
        if (this.flip.active && !this.flip.dragging) {
            if (this.flip.target === 1) {
                this.flip.progress = Math.min(1, this.flip.progress + dt * FLIP_SPEED);
                if (this.flip.progress >= 1) {
                    this.spreadIdx = this.flip.toSpread;
                    this.flip.active = false;
                    this._flipBgKey = null;
                    this._dirty = true;
                    if (typeof this.callbacks.onPageChange === 'function') {
                        this.callbacks.onPageChange(this.getCurrentPageIndex());
                    }
                    this._schedulePrewarm();
                }
            } else {
                this.flip.progress = Math.max(0, this.flip.progress - dt * FLIP_SPEED);
                if (this.flip.progress <= 0) {
                    this.flip.active = false;
                    this._flipBgKey = null;
                    this._dirty = true;
                }
            }
            this._dirty = true;
        }

        if (this.sel.isFlashActive()) {
            this._dirty = true;
        }

        if (!this._dirty) return;
        this._dirty = false;

        const ctx = this.ctx;
        const b = this._bookBounds();

        if (this.flip.active && this._ensureFlipBgCache(b)) {
            ctx.save();
            ctx.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);
            ctx.drawImage(this._flipBgCanvas, 0, 0, this.width, this.height);
            this._drawCylindricalWaveFlip(ctx, b);
            ctx.restore();
            return;
        }

        ctx.save();
        ctx.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);

        drawSceneBackground(ctx, this.width, this.height, this.theme, () => {
            this._flipBgKey = null;
            this._dirty = true;
        });

        this._drawHardcover(ctx, b);
        this._drawPaperEdges(ctx, b);
        this._drawStaticSpread(ctx, b);
        this._drawSpineShadow(ctx, b);

        if (this.flip.active) {
            this._drawCylindricalWaveFlip(ctx, b);
        } else if (this.hoverCurl > 0.002 && this.hoverSide) {
            this._drawHoverCornerCurl(ctx, b, this.hoverSide, this.hoverCurl);
        }

        ctx.restore();
    }

    _ensureFlipBgCache(b) {
        if (typeof document === 'undefined' || !document.createElement || !this.paginator || !this.theme) {
            return false;
        }
        const key = `${this.width}x${this.height}@${this.dpr}|${this.flip.fromSpread}|${this.flip.toSpread}|${this.flip.dir}|${this.theme.pageBg}|${this.theme.textColor}`;
        const pw = Math.max(1, Math.round(this.width * this.dpr));
        const ph = Math.max(1, Math.round(this.height * this.dpr));

        if (!this._flipBgCanvas) {
            this._flipBgCanvas = document.createElement('canvas');
        }
        if (this._flipBgKey === key && this._flipBgCanvas.width === pw && this._flipBgCanvas.height === ph) {
            return true;
        }

        this._flipBgCanvas.width = pw;
        this._flipBgCanvas.height = ph;
        const bgCtx = this._flipBgCanvas.getContext('2d');
        if (!bgCtx) return false;

        // Pre-warm both sides of the turning leaf so mid-flip (p=0.5) has zero synchronous render cost
        const frontPageIdx =
            this.flip.dir === 1 ? this.flip.fromSpread * 2 + 1 : this.flip.fromSpread * 2;
        const backPageIdx =
            this.flip.dir === 1 ? this.flip.toSpread * 2 : this.flip.toSpread * 2 + 1;
        const total = this.paginator.getPageCount();
        if (frontPageIdx >= 0 && frontPageIdx < total) {
            this.paginator.getPageCanvas(frontPageIdx, this.theme, this.dpr);
        }
        if (backPageIdx >= 0 && backPageIdx < total) {
            this.paginator.getPageCanvas(backPageIdx, this.theme, this.dpr);
        }

        bgCtx.save();
        bgCtx.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);
        drawSceneBackground(bgCtx, this.width, this.height, this.theme, () => {
            this._flipBgKey = null;
            this._dirty = true;
        });
        this._drawHardcover(bgCtx, b);
        this._drawPaperEdges(bgCtx, b);
        this._drawStaticSpread(bgCtx, b);
        this._drawSpineShadow(bgCtx, b);
        bgCtx.restore();

        this._flipBgKey = key;
        return true;
    }

    _schedulePrewarm() {
        if (this._prewarmTimer) {
            clearTimeout(this._prewarmTimer);
            this._prewarmTimer = null;
        }
        if (!this.paginator || !this.theme || typeof setTimeout !== 'function') return;
        this._prewarmTimer = setTimeout(() => {
            this._prewarmTimer = null;
            if (!this.paginator || !this.theme) return;
            const total = this.paginator.getPageCount();
            const candidates = [
                (this.spreadIdx + 1) * 2,
                (this.spreadIdx + 1) * 2 + 1,
                (this.spreadIdx - 1) * 2,
                (this.spreadIdx - 1) * 2 + 1,
            ];
            for (const idx of candidates) {
                if (idx >= 0 && idx < total) {
                    this.paginator.getPageCanvas(idx, this.theme, this.dpr);
                }
            }
        }, 30);
    }

    _drawHardcover(ctx, b) {
        const cx = b.left - COVER_PAD - EDGE_THICK;
        const cy = b.top - COVER_PAD;
        const cw = b.bookW + (COVER_PAD + EDGE_THICK) * 2;
        const ch = b.bookH + COVER_PAD * 2;
        const r = 8;

        ctx.save();
        // Drop shadow under book
        ctx.shadowColor = 'rgba(0,0,0,0.65)';
        ctx.shadowBlur = 28;
        ctx.shadowOffsetY = 12;

        ctx.fillStyle = this.theme.coverBg;
        this._roundRect(ctx, cx, cy, cw, ch, r);
        ctx.fill();
        ctx.restore();

        // Outer & inner embossed gold/copper border
        ctx.save();
        ctx.strokeStyle = this.theme.coverBorder;
        ctx.lineWidth = 1.5;
        this._roundRect(ctx, cx + 4, cy + 4, cw - 8, ch - 8, 6);
        ctx.stroke();

        ctx.strokeStyle = this.theme.accent;
        ctx.globalAlpha = 0.45;
        ctx.lineWidth = 0.8;
        this._roundRect(ctx, cx + 8, cy + 8, cw - 16, ch - 16, 4);
        ctx.stroke();
        ctx.restore();

        // 4 Copper/Brass corner fittings
        const cornerSize = 22;
        const corners = [
            { x: cx + 2, y: cy + 2, sx: 1, sy: 1 },
            { x: cx + cw - 2, y: cy + 2, sx: -1, sy: 1 },
            { x: cx + 2, y: cy + ch - 2, sx: 1, sy: -1 },
            { x: cx + cw - 2, y: cy + ch - 2, sx: -1, sy: -1 },
        ];
        for (const c of corners) {
            ctx.save();
            ctx.translate(c.x, c.y);
            ctx.scale(c.sx, c.sy);
            const grad = ctx.createLinearGradient(0, 0, cornerSize, cornerSize);
            grad.addColorStop(0, this.theme.accentBright);
            grad.addColorStop(0.55, this.theme.accent);
            grad.addColorStop(1, '#5a3f1a');
            ctx.fillStyle = grad;
            ctx.beginPath();
            ctx.moveTo(0, 0);
            ctx.lineTo(cornerSize, 0);
            ctx.lineTo(cornerSize - 6, 5);
            ctx.lineTo(5, 5);
            ctx.lineTo(5, cornerSize - 6);
            ctx.lineTo(0, cornerSize);
            ctx.closePath();
            ctx.fill();

            // Corner rivet
            ctx.fillStyle = '#f2d492';
            ctx.beginPath();
            ctx.arc(3.5, 3.5, 1.5, 0, Math.PI * 2);
            ctx.fill();
            ctx.restore();
        }
    }

    _drawPaperEdges(ctx, b) {
        const layers = 5;
        const step = EDGE_THICK / layers;
        ctx.save();
        for (let i = 0; i < layers; i++) {
            const offset = EDGE_THICK - i * step;
            // Left block edge
            ctx.fillStyle = i % 2 === 0 ? this.theme.edgeColor : this.theme.edgeLine;
            ctx.fillRect(b.left - offset, b.top + i * 0.6, step, b.bookH - i * 1.2);
            // Right block edge
            ctx.fillRect(b.right + offset - step, b.top + i * 0.6, step, b.bookH - i * 1.2);
        }
        ctx.restore();
    }

    _drawPageOrBlank(ctx, pageIndex, x, y) {
        const total = this.paginator.getPageCount();
        if (pageIndex >= 0 && pageIndex < total) {
            const off = this.paginator.getPageCanvas(pageIndex, this.theme, this.dpr);
            if (off) {
                ctx.drawImage(off, x, y, this.pageW, this.pageH);
                return;
            }
        }
        ctx.fillStyle = this.theme.pageBg;
        ctx.fillRect(x, y, this.pageW, this.pageH);
    }

    _drawStaticSpread(ctx, b) {
        if (!this.flip.active) {
            const leftIdx = this.spreadIdx * 2;
            const rightIdx = this.spreadIdx * 2 + 1;
            this._drawPageOrBlank(ctx, leftIdx, b.left, b.top);
            this._drawPageOrBlank(ctx, rightIdx, b.centerX, b.top);
            const now = performance.now();
            this.sel.drawPageOverlays(ctx, this.paginator, leftIdx, b.left, b.top, this.theme, now, {
                viewportHeight: this.height,
            });
            this.sel.drawPageOverlays(ctx, this.paginator, rightIdx, b.centerX, b.top, this.theme, now, {
                viewportHeight: this.height,
            });
            return;
        }

        // During flip, underlying spread shows the revealed side
        if (this.flip.dir === 1) {
            this._drawPageOrBlank(ctx, this.flip.fromSpread * 2, b.left, b.top);
            this._drawPageOrBlank(ctx, this.flip.toSpread * 2 + 1, b.centerX, b.top);
        } else {
            this._drawPageOrBlank(ctx, this.flip.toSpread * 2, b.left, b.top);
            this._drawPageOrBlank(ctx, this.flip.fromSpread * 2 + 1, b.centerX, b.top);
        }
    }

    _drawSpineShadow(ctx, b) {
        ctx.save();
        const w = 26;
        const grad = ctx.createLinearGradient(b.centerX - w, 0, b.centerX + w, 0);
        grad.addColorStop(0, 'rgba(0,0,0,0)');
        grad.addColorStop(0.35, this.theme.spineMid);
        grad.addColorStop(0.5, this.theme.spineDark);
        grad.addColorStop(0.65, this.theme.spineMid);
        grad.addColorStop(1, 'rgba(0,0,0,0)');
        ctx.fillStyle = grad;
        ctx.fillRect(b.centerX - w, b.top, w * 2, b.bookH);
        ctx.restore();
    }

    _drawCylindricalWaveFlip(ctx, b) {
        const rawP = Math.max(0.001, Math.min(0.999, this.flip.progress));
        const p = this.flip.dragging
            ? rawP
            : Math.max(0.001, Math.min(0.999, 0.5 - 0.5 * Math.cos(rawP * Math.PI)));
        const theta = p * Math.PI;
        const liftFactor = Math.sin(theta);

        // Determine which page is on front vs back of the turning leaf
        const frontPageIdx =
            this.flip.dir === 1 ? this.flip.fromSpread * 2 + 1 : this.flip.fromSpread * 2;
        const backPageIdx =
            this.flip.dir === 1 ? this.flip.toSpread * 2 : this.flip.toSpread * 2 + 1;

        const showingFront = p < 0.5;
        const pageIdx = showingFront ? frontPageIdx : backPageIdx;
        const pageCanvas = this.paginator.getPageCanvas(pageIdx, this.theme, this.dpr);

        // Cast shadow onto underlying static spread
        ctx.save();
        const shadowSpread = 32 + liftFactor * 48;
        const tipX =
            this.flip.dir === 1
                ? b.centerX + Math.cos(theta) * this.pageW
                : b.centerX - Math.cos(theta) * this.pageW;
        const sGrad = ctx.createLinearGradient(tipX - shadowSpread, 0, tipX + shadowSpread, 0);
        sGrad.addColorStop(0, 'rgba(0,0,0,0)');
        sGrad.addColorStop(0.5, `rgba(0,0,0,${(0.36 * liftFactor).toFixed(3)})`);
        sGrad.addColorStop(1, 'rgba(0,0,0,0)');
        ctx.fillStyle = sGrad;
        ctx.fillRect(b.left, b.top, b.bookW, b.bookH);
        ctx.restore();

        // Strip rendering along page width
        const numStrips = NUM_FLIP_STRIPS;
        const srcStripW = pageCanvas ? pageCanvas.width / numStrips : 1;

        ctx.save();
        for (let i = 0; i < numStrips; i++) {
            const u = (i + 0.5) / numStrips; // 0 at spine, 1 at outer edge
            const nextU = (i + 1) / numStrips;
            const prevU = i / numStrips;

            // Cylindrical wave X projection + S-wave lift
            const wavePhase = Math.sin(u * Math.PI);
            const projX0 = Math.cos(theta) * (prevU * this.pageW) - wavePhase * 12 * liftFactor;
            const projX1 = Math.cos(theta) * (nextU * this.pageW) - wavePhase * 12 * liftFactor;

            const destX0 = this.flip.dir === 1 ? b.centerX + projX0 : b.centerX - projX0;
            const destX1 = this.flip.dir === 1 ? b.centerX + projX1 : b.centerX - projX1;

            const drawX = Math.min(destX0, destX1);
            const drawW = Math.max(0.9, Math.abs(destX1 - destX0) + 0.6);

            const liftY = -wavePhase * 18 * liftFactor;
            const scaleY = 1 + wavePhase * 0.025 * liftFactor;
            const drawH = this.pageH * scaleY;
            const drawY = b.top + liftY - (drawH - this.pageH) * 0.5;

            if (pageCanvas) {
                const srcIdx = showingFront ? i : numStrips - 1 - i;
                const sx = srcIdx * srcStripW;
                ctx.drawImage(
                    pageCanvas,
                    sx,
                    0,
                    srcStripW,
                    pageCanvas.height,
                    drawX,
                    drawY,
                    drawW,
                    drawH
                );
            } else {
                ctx.fillStyle = this.theme.pageBg;
                ctx.fillRect(drawX, drawY, drawW, drawH);
            }
        }

        // Specular highlight along wave crest
        const crestU = 0.52;
        const crestProj = Math.cos(theta) * (crestU * this.pageW);
        const crestX = this.flip.dir === 1 ? b.centerX + crestProj : b.centerX - crestProj;
        const hiGrad = ctx.createLinearGradient(crestX - 28, 0, crestX + 28, 0);
        hiGrad.addColorStop(0, 'rgba(255,255,255,0)');
        hiGrad.addColorStop(0.5, `rgba(255,248,225,${(0.18 * liftFactor).toFixed(3)})`);
        hiGrad.addColorStop(1, 'rgba(255,255,255,0)');
        ctx.fillStyle = hiGrad;
        ctx.fillRect(crestX - 28, b.top - 16, 56, b.bookH + 24);
        ctx.restore();
    }

    _drawHoverCornerCurl(ctx, b, side, curl) {
        const curlSize = Math.round(44 + curl * 420);
        const isRight = side === 'right';
        const cornerX = isRight ? b.right : b.left;
        const cornerY = b.bottom;
        const dirX = isRight ? -1 : 1;

        ctx.save();
        // Shadow under lifted corner
        ctx.fillStyle = 'rgba(0,0,0,0.28)';
        ctx.beginPath();
        ctx.moveTo(cornerX, cornerY);
        ctx.lineTo(cornerX + dirX * curlSize * 1.15, cornerY);
        ctx.lineTo(cornerX, cornerY - curlSize * 1.15);
        ctx.closePath();
        ctx.fill();

        // Folded triangle back
        const grad = ctx.createLinearGradient(
            cornerX,
            cornerY,
            cornerX + dirX * curlSize,
            cornerY - curlSize
        );
        grad.addColorStop(0, this.theme.edgeColor);
        grad.addColorStop(1, this.theme.pageBg);
        ctx.fillStyle = grad;
        ctx.beginPath();
        ctx.moveTo(cornerX, cornerY - curlSize);
        ctx.lineTo(cornerX + dirX * curlSize, cornerY);
        ctx.lineTo(cornerX + dirX * curlSize * 0.28, cornerY - curlSize * 0.28);
        ctx.closePath();
        ctx.fill();
        ctx.restore();
    }

    _roundRect(ctx, x, y, w, h, r) {
        ctx.beginPath();
        ctx.moveTo(x + r, y);
        ctx.lineTo(x + w - r, y);
        ctx.quadraticCurveTo(x + w, y, x + w, y + r);
        ctx.lineTo(x + w, y + h - r);
        ctx.quadraticCurveTo(x + w, y + h, x + w - r, y + h);
        ctx.lineTo(x + r, y + h);
        ctx.quadraticCurveTo(x, y + h, x, y + h - r);
        ctx.lineTo(x, y + r);
        ctx.quadraticCurveTo(x, y, x + r, y);
        ctx.closePath();
    }

    destroy() {
        this.sel.cancelTouchLongPress();
        if (this._prewarmTimer) {
            clearTimeout(this._prewarmTimer);
            this._prewarmTimer = null;
        }
        this._flipBgCanvas = null;
        this._flipBgKey = null;
        if (this.canvas) {
            this.canvas.style.cursor = 'default';
        }
        this.canvas = null;
        this.ctx = null;
        this.paginator = null;
    }
}
