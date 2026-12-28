import { drawSceneBackground } from './theme.js';
import { SelectionController } from './SelectionHelper.js';

const FLIGHT_SPEED = 4.5; // ~222 ms per sheet flight

function fanAngleForPage(pageIdx) {
    // Deterministic angle in [-2.5, +2.5] degrees
    const hash = Math.sin(pageIdx * 12.9898 + 78.233) * 43758.5453;
    const frac = hash - Math.floor(hash);
    return ((frac * 5) - 2.5) * (Math.PI / 180);
}

function fanOffsetForPage(pageIdx) {
    const h1 = Math.sin(pageIdx * 7.13) * 0.5 + 0.5;
    const h2 = Math.cos(pageIdx * 5.71) * 0.5 + 0.5;
    return {
        dx: (h1 - 0.5) * 14,
        dy: (h2 - 0.5) * 10,
    };
}

export class DeskRenderer {
    constructor() {
        this.canvas = null;
        this.ctx = null;
        this.paginator = null;
        this.theme = null;
        this.callbacks = {};
        this.width = 0;
        this.height = 0;
        this.dpr = 1;
        this.pageW = 480;
        this.pageH = 660;
        this.pageIdx = 0;

        this.flight = {
            active: false,
            dir: 1, // +1 right->left, -1 left->right
            t: 0, // 0..1
            target: 1,
            dragging: false,
            movingPageIdx: 0,
            startX: 0,
            startY: 0,
            lastX: 0,
            vx: 0,
            moved: false,
        };

        this._lastWheelAt = 0;
        this._dirty = true;
        this.sel = new SelectionController();
        this._hadSelectionOnDown = false;
        this._flightBgCanvas = null;
        this._flightBgKey = null;
        this._prewarmTimer = null;
    }

    mount(canvas, paginator, theme, callbacks = {}) {
        this.canvas = canvas;
        this.ctx = canvas.getContext('2d');
        this.paginator = paginator;
        this.theme = theme;
        this.callbacks = callbacks;
        this._flightBgKey = null;
        this._dirty = true;
        this._schedulePrewarm();
    }

    setTheme(theme) {
        this.theme = theme;
        this._flightBgKey = null;
        this._dirty = true;
    }

    onResize(width, height, dpr) {
        this.width = width;
        this.height = height;
        this.dpr = dpr || 1;
        this._flightBgKey = null;
        this._dirty = true;
    }

    getPageLayout(width, height, settings = {}) {
        const pageH = Math.max(360, Math.floor(height - 44));
        const maxByW = Math.max(280, Math.round(width * 0.45));
        const pageW = Math.min(Math.round(pageH * 0.72), maxByW);

        this.pageW = pageW;
        this.pageH = pageH;

        return {
            pageW,
            pageH,
            paddingTop: 48,
            paddingBottom: 42,
            paddingX: Math.max(32, Math.round(pageW * 0.09)),
            showHeader: true,
            showFooter: true,
        };
    }

    getCurrentPageIndex() {
        return this.pageIdx;
    }

    getVisiblePageIndices() {
        const count = this.paginator ? this.paginator.getPageCount() : 0;
        if (this.pageIdx >= 0 && this.pageIdx < count) return [this.pageIdx];
        return [];
    }

    getStatusLabel() {
        const total = this.paginator ? this.paginator.getPageCount() : 1;
        return `Лист ${this.pageIdx + 1} / ${total}`;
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

    goToPage(index) {
        const total = this.paginator ? this.paginator.getPageCount() : 1;
        this.pageIdx = Math.max(0, Math.min(total - 1, index || 0));
        this.flight.active = false;
        this.flight.dragging = false;
        this._flightBgKey = null;
        if (this.sel.clearSelection()) {
            this.callbacks.onSelectionClear?.();
        }
        this._dirty = true;
        this._schedulePrewarm();
    }

    _finishActiveFlightImmediately() {
        if (!this.flight.active) return;
        if (this.flight.target === 1) {
            this.pageIdx = this.flight.dir === 1 ? this.pageIdx + 1 : this.pageIdx - 1;
            if (typeof this.callbacks.onPageChange === 'function') {
                this.callbacks.onPageChange(this.pageIdx);
            }
        }
        this.flight.active = false;
        this.flight.dragging = false;
        this._flightBgKey = null;
    }

    nextPage() {
        if (this.flight.active && this.flight.dragging) return;
        if (this.flight.active && !this.flight.dragging) {
            this._finishActiveFlightImmediately();
        }
        const total = this.paginator ? this.paginator.getPageCount() : 1;
        if (this.pageIdx >= total - 1) {
            if (typeof this.callbacks.onChapterEdge === 'function') {
                this.callbacks.onChapterEdge(1);
            }
            return;
        }
        if (this.sel.clearSelection()) {
            this.callbacks.onSelectionClear?.();
        }
        this._flightBgKey = null;
        this.flight = {
            active: true,
            dir: 1,
            t: 0.02,
            target: 1,
            dragging: false,
            movingPageIdx: this.pageIdx,
            startX: 0,
            startY: 0,
            lastX: 0,
            vx: 0,
            moved: false,
        };
        this._dirty = true;
    }

    prevPage() {
        if (this.flight.active && this.flight.dragging) return;
        if (this.flight.active && !this.flight.dragging) {
            this._finishActiveFlightImmediately();
        }
        if (this.pageIdx <= 0) {
            if (typeof this.callbacks.onChapterEdge === 'function') {
                this.callbacks.onChapterEdge(-1);
            }
            return;
        }
        if (this.sel.clearSelection()) {
            this.callbacks.onSelectionClear?.();
        }
        this._flightBgKey = null;
        this.flight = {
            active: true,
            dir: -1,
            t: 0.02,
            target: 1,
            dragging: false,
            movingPageIdx: this.pageIdx - 1,
            startX: 0,
            startY: 0,
            lastX: 0,
            vx: 0,
            moved: false,
        };
        this._dirty = true;
    }

    _stackPositions() {
        const centerY = Math.round(this.height * 0.5);
        const shift = Math.min(Math.round(this.pageW * 0.56), Math.round(this.width * 0.23));
        const rightCenterX = Math.round(this.width * 0.5 + shift * 0.65);
        const leftCenterX = Math.round(this.width * 0.5 - shift * 1.05);
        return {
            rightX: rightCenterX - Math.round(this.pageW * 0.5),
            rightY: centerY - Math.round(this.pageH * 0.5),
            leftX: leftCenterX - Math.round(this.pageW * 0.5),
            leftY: centerY - Math.round(this.pageH * 0.5),
            rightCenterX,
            leftCenterX,
            centerY,
        };
    }

    _canvasCoords(e) {
        const rect = this.canvas.getBoundingClientRect();
        return { x: e.clientX - rect.left, y: e.clientY - rect.top };
    }

    _pageSlots(pos) {
        return [{ pageIdx: this.pageIdx, x: pos.rightX, y: pos.rightY }];
    }

    onPointerDown(e) {
        if (e.pointerType !== 'touch' && e.button !== 0) return;
        const { x, y } = this._canvasCoords(e);
        const pos = this._stackPositions();
        const total = this.paginator ? this.paginator.getPageCount() : 1;
        this._hadSelectionOnDown = false;

        if (e.pointerType === 'touch' && this.sel.hasSelection() && this.paginator) {
            const handleHit = this.sel.hitTestTouchHandle(
                this.paginator,
                this._pageSlots(pos),
                x,
                y,
                this.height
            );
            if (handleHit && this.sel.startHandleDrag(handleHit)) {
                this.flight.dragging = false;
                this._dirty = true;
                return;
            }
            this._hadSelectionOnDown = true;
        }

        this.flight.startX = x;
        this.flight.startY = y;
        this.flight.lastX = x;
        this.flight.vx = 0;
        this.flight.moved = false;

        const inRight =
            x >= pos.rightX && x <= pos.rightX + this.pageW && y >= pos.rightY && y <= pos.rightY + this.pageH;
        const inLeft =
            x >= pos.leftX && x <= pos.leftX + this.pageW && y >= pos.leftY && y <= pos.leftY + this.pageH;

        if (e.pointerType !== 'touch' && inRight && this.paginator) {
            const fn = this.paginator.hitTestFootnote(this.pageIdx, x - pos.rightX, y - pos.rightY);
            if (!fn) {
                const hit = this.paginator.hitTestPosition(this.pageIdx, x - pos.rightX, y - pos.rightY);
                if (hit && hit.exact) {
                    this.sel.startPending(hit.charOffset, x, y);
                    return;
                }
            }
        }

        if (inRight && this.pageIdx < total - 1) {
            if (e.pointerType !== 'touch' && this.sel.clearSelection()) {
                this.callbacks.onSelectionClear?.();
            }
            this.flight.active = true;
            this.flight.dragging = true;
            this.flight.dir = 1;
            this.flight.t = 0.01;
            this.flight.target = 0;
            this.flight.movingPageIdx = this.pageIdx;
            this._dirty = true;
        } else if (inLeft && this.pageIdx > 0) {
            if (e.pointerType !== 'touch' && this.sel.clearSelection()) {
                this.callbacks.onSelectionClear?.();
            }
            this.flight.active = true;
            this.flight.dragging = true;
            this.flight.dir = -1;
            this.flight.t = 0.01;
            this.flight.target = 0;
            this.flight.movingPageIdx = this.pageIdx - 1;
            this._dirty = true;
        }

        if (e.pointerType === 'touch' && !this._hadSelectionOnDown && inRight && this.paginator) {
            this.sel.startTouchLongPress(x, y, (sx, sy) => {
                if (this.flight.moved || !this.paginator) return;
                const fn = this.paginator.hitTestFootnote(this.pageIdx, sx - pos.rightX, sy - pos.rightY);
                if (fn) return;
                const word = this.paginator.hitTestWord(this.pageIdx, sx - pos.rightX, sy - pos.rightY);
                if (!word) return;
                if (this.sel.activateWordTouch(word)) {
                    this.flight.dragging = false;
                    this.flight.active = false;
                    this.flight.moved = false;
                    this._dirty = true;
                    this.callbacks.onSelectionHaptic?.();
                    this.callbacks.onNeedRender?.();
                }
            });
        }
    }

    onPointerMove(e) {
        const { x, y } = this._canvasCoords(e);
        const pos = this._stackPositions();

        if (this.sel.isTouchActive()) {
            const updated = this.sel.updateTouchDrag(x, y, (px, py) => {
                const hit = this.paginator?.hitTestPosition(this.pageIdx, px - pos.rightX, py - pos.rightY);
                return hit ? hit.charOffset : null;
            });
            if (updated) {
                this._dirty = true;
            }
            return;
        }

        if (this.sel.hasTouchPending() && this.sel.hasMovedBeyondTouchSlop(x, y)) {
            this.sel.cancelTouchLongPress();
        }

        if (this.sel.hasPending() || this.sel.isDragging()) {
            const updated = this.sel.updateDrag(x, y, (px, py) => {
                const hit = this.paginator?.hitTestPosition(this.pageIdx, px - pos.rightX, py - pos.rightY);
                return hit ? hit.charOffset : null;
            });
            if (updated) {
                this.canvas.style.cursor = 'text';
                this._dirty = true;
                return;
            }
        }

        if (this.flight.dragging) {
            const dx = x - this.flight.startX;
            if (Math.abs(dx) > 6) {
                this.flight.moved = true;
                this.sel.cancelTouchLongPress();
                if (this._hadSelectionOnDown) {
                    this._hadSelectionOnDown = false;
                    if (this.sel.clearSelection()) {
                        this.callbacks.onSelectionClear?.();
                    }
                }
            }
            this.flight.vx = x - this.flight.lastX;
            this.flight.lastX = x;

            const span = Math.max(140, pos.rightCenterX - pos.leftCenterX);
            const rawT = this.flight.dir === 1 ? -dx / span : dx / span;
            this.flight.t = Math.max(0.01, Math.min(0.99, rawT));
            this._dirty = true;
            return;
        }

        // Footnote / annotation / text cursor
        if (
            this.paginator &&
            x >= pos.rightX &&
            x <= pos.rightX + this.pageW &&
            y >= pos.rightY &&
            y <= pos.rightY + this.pageH
        ) {
            const lx = x - pos.rightX;
            const ly = y - pos.rightY;
            const fn = this.paginator.hitTestFootnote(this.pageIdx, lx, ly);
            const ann = fn ? null : this.paginator.hitTestAnnotation(this.pageIdx, lx, ly);
            const vocab =
                fn || ann || typeof this.paginator.hitTestVocab !== 'function'
                    ? null
                    : this.paginator.hitTestVocab(this.pageIdx, lx, ly);
            if (fn || ann || vocab) {
                this.canvas.style.cursor = 'pointer';
            } else {
                const hit = this.paginator.hitTestPosition(this.pageIdx, lx, ly);
                this.canvas.style.cursor = hit && hit.exact ? 'text' : 'grab';
            }
        } else {
            this.canvas.style.cursor = 'default';
        }
    }

    onPointerCancel() {
        this.sel.cancelTouchLongPress();
        this._hadSelectionOnDown = false;
        if (this.sel.isTouchActive()) {
            const pos = this._stackPositions();
            const res = this.sel.finishTouchSelection(this.paginator, this._pageSlots(pos), this.canvas);
            this._dirty = true;
            if (res.payload) {
                this.callbacks.onSelectionComplete?.(res.payload);
            } else {
                this.callbacks.onSelectionClear?.();
            }
            return;
        }
        if (this.flight.dragging) {
            this.flight.dragging = false;
            this.flight.target = 0;
            this._dirty = true;
        }
    }

    onPointerUp(e) {
        const { x, y } = this._canvasCoords(e);
        const pos = this._stackPositions();
        this.sel.cancelTouchLongPress();

        if (this.sel.isTouchActive()) {
            const res = this.sel.finishTouchSelection(this.paginator, this._pageSlots(pos), this.canvas);
            this._dirty = true;
            if (res.payload) {
                this.callbacks.onSelectionComplete?.(res.payload);
            } else {
                this.callbacks.onSelectionClear?.();
            }
            return;
        }

        if (this.sel.isDragging()) {
            const res = this.sel.finishDrag(this.paginator, this._pageSlots(pos), this.canvas);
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

        if (this.flight.dragging) {
            this.flight.dragging = false;
            if (!this.flight.moved && Math.abs(x - this.flight.startX) < 6) {
                this.flight.active = false;
                this._handleClick(x, y, e.clientX, e.clientY, pos);
                return;
            }
            const fast = this.flight.dir === 1 ? this.flight.vx < -4 : this.flight.vx > 4;
            this.flight.target = this.flight.t > 0.28 || fast ? 1 : 0;
            this._dirty = true;
            return;
        }

        if (Math.abs(x - (this.flight.startX || x)) < 8 && Math.abs(y - (this.flight.startY || y)) < 8) {
            this._handleClick(x, y, e.clientX, e.clientY, pos);
        }
    }

    onDoubleClick(e) {
        const { x, y } = this._canvasCoords(e);
        const pos = this._stackPositions();
        if (
            !this.paginator ||
            x < pos.rightX ||
            x > pos.rightX + this.pageW ||
            y < pos.rightY ||
            y > pos.rightY + this.pageH
        ) {
            return;
        }
        const word = this.paginator.hitTestWord(this.pageIdx, x - pos.rightX, y - pos.rightY);
        if (!word) return;
        const payload = this.sel.selectRange(this.paginator, word.startChar, word.endChar, this._pageSlots(pos), this.canvas);
        this._dirty = true;
        if (payload) {
            this.callbacks.onSelectionComplete?.(payload);
        }
    }

    onPointerLeave() {
        if (this.sel.isDragging()) {
            const pos = this._stackPositions();
            const res = this.sel.finishDrag(this.paginator, this._pageSlots(pos), this.canvas);
            this._dirty = true;
            if (res.payload) {
                this.callbacks.onSelectionComplete?.(res.payload);
            }
        }
        this.sel.pending = null;
        if (this.flight.dragging) {
            this.flight.dragging = false;
            this.flight.target = this.flight.t > 0.35 ? 1 : 0;
            this._dirty = true;
        }
    }

    _handleClick(x, y, clientX, clientY, pos) {
        if (this.sel.clearSelection()) {
            this._dirty = true;
            this.callbacks.onSelectionClear?.();
            return;
        }
        if (
            this.paginator &&
            x >= pos.rightX &&
            x <= pos.rightX + this.pageW &&
            y >= pos.rightY &&
            y <= pos.rightY + this.pageH
        ) {
            const lx = x - pos.rightX;
            const ly = y - pos.rightY;
            const fn = this.paginator.hitTestFootnote(this.pageIdx, lx, ly);
            if (fn && typeof this.callbacks.onFootnoteClick === 'function') {
                this.callbacks.onFootnoteClick(fn.noteId, clientX, clientY);
                return;
            }
            const ann = this.paginator.hitTestAnnotation(this.pageIdx, lx, ly);
            if (ann && typeof this.callbacks.onAnnotationClick === 'function') {
                this.callbacks.onAnnotationClick(ann, clientX, clientY);
                return;
            }
            const vocab =
                typeof this.paginator.hitTestVocab === 'function'
                    ? this.paginator.hitTestVocab(this.pageIdx, lx, ly)
                    : null;
            if (vocab && typeof this.callbacks.onVocabClick === 'function') {
                this.callbacks.onVocabClick(vocab, clientX, clientY);
                return;
            }
            this.nextPage();
            return;
        }
        if (x < pos.rightX) {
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

        if (this.flight.active && !this.flight.dragging) {
            if (this.flight.target === 1) {
                this.flight.t = Math.min(1, this.flight.t + dt * FLIGHT_SPEED);
                if (this.flight.t >= 1) {
                    this.pageIdx = this.flight.dir === 1 ? this.pageIdx + 1 : this.pageIdx - 1;
                    this.flight.active = false;
                    this._flightBgKey = null;
                    if (typeof this.callbacks.onPageChange === 'function') {
                        this.callbacks.onPageChange(this.pageIdx);
                    }
                    this._schedulePrewarm();
                }
            } else {
                this.flight.t = Math.max(0, this.flight.t - dt * FLIGHT_SPEED);
                if (this.flight.t <= 0) {
                    this.flight.active = false;
                    this._flightBgKey = null;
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
        const pos = this._stackPositions();

        if (this.flight.active && this._ensureFlightBgCache(pos)) {
            ctx.save();
            ctx.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);
            ctx.drawImage(this._flightBgCanvas, 0, 0, this.width, this.height);
            this._drawFlyingSheet(ctx, pos);
            ctx.restore();
            return;
        }

        ctx.save();
        ctx.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);

        drawSceneBackground(ctx, this.width, this.height, this.theme, () => {
            this._flightBgKey = null;
            this._dirty = true;
        });

        this._drawLeftFanStack(ctx, pos);
        this._drawRightStack(ctx, pos);

        if (this.flight.active) {
            this._drawFlyingSheet(ctx, pos);
        }

        ctx.restore();
    }

    _ensureFlightBgCache(pos) {
        if (typeof document === 'undefined' || !document.createElement || !this.paginator || !this.theme) {
            return false;
        }
        const key = `${this.width}x${this.height}@${this.dpr}|${this.pageIdx}|${this.flight.dir}|${this.flight.movingPageIdx}|${this.theme.pageBg}|${this.theme.textColor}`;
        const pw = Math.max(1, Math.round(this.width * this.dpr));
        const ph = Math.max(1, Math.round(this.height * this.dpr));

        if (!this._flightBgCanvas) {
            this._flightBgCanvas = document.createElement('canvas');
        }
        if (this._flightBgKey === key && this._flightBgCanvas.width === pw && this._flightBgCanvas.height === ph) {
            return true;
        }

        this._flightBgCanvas.width = pw;
        this._flightBgCanvas.height = ph;
        const bgCtx = this._flightBgCanvas.getContext('2d');
        if (!bgCtx) return false;

        const total = this.paginator.getPageCount();
        if (this.flight.movingPageIdx >= 0 && this.flight.movingPageIdx < total) {
            this.paginator.getPageCanvas(this.flight.movingPageIdx, this.theme, this.dpr);
        }

        bgCtx.save();
        bgCtx.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);
        drawSceneBackground(bgCtx, this.width, this.height, this.theme, () => {
            this._flightBgKey = null;
            this._dirty = true;
        });
        this._drawLeftFanStack(bgCtx, pos);
        this._drawRightStack(bgCtx, pos);
        bgCtx.restore();

        this._flightBgKey = key;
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
            for (const idx of [this.pageIdx + 1, this.pageIdx - 1]) {
                if (idx >= 0 && idx < total) {
                    this.paginator.getPageCanvas(idx, this.theme, this.dpr);
                }
            }
        }, 30);
    }

    _drawLeftFanStack(ctx, pos) {
        // Show up to 6 previously read sheets, excluding one currently flying back
        const topLeftIdx =
            this.flight.active && this.flight.dir === -1 ? this.pageIdx - 2 : this.pageIdx - 1;
        if (topLeftIdx < 0) return;

        const firstShown = Math.max(0, topLeftIdx - 5);
        for (let idx = firstShown; idx <= topLeftIdx; idx++) {
            const off = fanOffsetForPage(idx);
            const angle = fanAngleForPage(idx);
            const sheetCanvas = this.paginator.getPageCanvas(idx, this.theme, this.dpr);

            ctx.save();
            ctx.translate(pos.leftCenterX + off.dx, pos.centerY + off.dy);
            ctx.rotate(angle);
            ctx.shadowColor = 'rgba(0,0,0,0.34)';
            ctx.shadowBlur = 12;
            ctx.shadowOffsetX = 2;
            ctx.shadowOffsetY = 5;

            if (sheetCanvas) {
                ctx.drawImage(sheetCanvas, -this.pageW * 0.5, -this.pageH * 0.5, this.pageW, this.pageH);
            } else {
                ctx.fillStyle = this.theme.pageBg;
                ctx.fillRect(-this.pageW * 0.5, -this.pageH * 0.5, this.pageW, this.pageH);
            }

            ctx.strokeStyle = this.theme.isDark ? 'rgba(200,162,88,0.16)' : 'rgba(43,33,22,0.16)';
            ctx.lineWidth = 1;
            ctx.strokeRect(-this.pageW * 0.5, -this.pageH * 0.5, this.pageW, this.pageH);
            ctx.restore();
        }
    }

    _drawRightStack(ctx, pos) {
        const total = this.paginator.getPageCount();
        const underCount = Math.min(4, Math.max(0, total - 1 - this.pageIdx));

        // Underlying stack thickness edges
        for (let i = underCount; i >= 1; i--) {
            ctx.save();
            ctx.shadowColor = 'rgba(0,0,0,0.28)';
            ctx.shadowBlur = 8;
            ctx.shadowOffsetY = 4;
            ctx.fillStyle = i % 2 === 0 ? this.theme.edgeColor : this.theme.pageBg;
            ctx.fillRect(pos.rightX + i * 2.5, pos.rightY + i * 2.5, this.pageW, this.pageH);
            ctx.strokeStyle = this.theme.edgeLine;
            ctx.lineWidth = 0.8;
            ctx.strokeRect(pos.rightX + i * 2.5, pos.rightY + i * 2.5, this.pageW, this.pageH);
            ctx.restore();
        }

        // Top static sheet on right stack
        const visibleRightIdx =
            this.flight.active && this.flight.dir === 1 ? this.pageIdx + 1 : this.pageIdx;

        if (visibleRightIdx < total) {
            const sheetCanvas = this.paginator.getPageCanvas(visibleRightIdx, this.theme, this.dpr);
            ctx.save();
            ctx.shadowColor = 'rgba(0,0,0,0.42)';
            ctx.shadowBlur = 16;
            ctx.shadowOffsetX = -2;
            ctx.shadowOffsetY = 7;

            if (sheetCanvas) {
                ctx.drawImage(sheetCanvas, pos.rightX, pos.rightY, this.pageW, this.pageH);
            } else {
                ctx.fillStyle = this.theme.pageBg;
                ctx.fillRect(pos.rightX, pos.rightY, this.pageW, this.pageH);
            }
            if (!this.flight.active) {
                this.sel.drawPageOverlays(
                    ctx,
                    this.paginator,
                    visibleRightIdx,
                    pos.rightX,
                    pos.rightY,
                    this.theme,
                    performance.now(),
                    { viewportHeight: this.height }
                );
            }
            ctx.strokeStyle = this.theme.isDark ? 'rgba(200,162,88,0.22)' : 'rgba(43,33,22,0.18)';
            ctx.lineWidth = 1;
            ctx.strokeRect(pos.rightX, pos.rightY, this.pageW, this.pageH);
            ctx.restore();
        }

        // Decorative bronze paperclip in top-left corner of right stack
        this._drawBronzeClip(ctx, pos.rightX + 22, pos.rightY - 6);
    }

    _drawBronzeClip(ctx, x, y) {
        ctx.save();
        ctx.translate(x, y);
        ctx.rotate(-0.08);
        ctx.shadowColor = 'rgba(0,0,0,0.45)';
        ctx.shadowBlur = 4;
        ctx.shadowOffsetY = 2;

        const grad = ctx.createLinearGradient(0, 0, 14, 34);
        grad.addColorStop(0, '#e3be76');
        grad.addColorStop(0.5, '#9c7838');
        grad.addColorStop(1, '#63471b');

        ctx.strokeStyle = grad;
        ctx.lineWidth = 2.4;
        ctx.lineCap = 'round';
        ctx.lineJoin = 'round';
        ctx.beginPath();
        ctx.moveTo(2, 16);
        ctx.lineTo(2, 6);
        ctx.arc(7, 6, 5, Math.PI, 0, false);
        ctx.lineTo(12, 26);
        ctx.arc(7.5, 26, 4.5, 0, Math.PI, false);
        ctx.lineTo(3, 12);
        ctx.arc(6.5, 12, 3.5, Math.PI, 0, false);
        ctx.lineTo(10, 22);
        ctx.stroke();
        ctx.restore();
    }

    _drawFlyingSheet(ctx, pos) {
        const rawT = this.flight.t;
        const easeT = rawT < 0.5 ? 2 * rawT * rawT : 1 - Math.pow(-2 * rawT + 2, 2) / 2;
        const idx = this.flight.movingPageIdx;
        const fanOff = fanOffsetForPage(idx);
        const fanAng = fanAngleForPage(idx);

        const fromX = this.flight.dir === 1 ? pos.rightCenterX : pos.leftCenterX + fanOff.dx;
        const fromY = this.flight.dir === 1 ? pos.centerY : pos.centerY + fanOff.dy;
        const fromAng = this.flight.dir === 1 ? 0 : fanAng;

        const toX = this.flight.dir === 1 ? pos.leftCenterX + fanOff.dx : pos.rightCenterX;
        const toY = this.flight.dir === 1 ? pos.centerY + fanOff.dy : pos.centerY;
        const toAng = this.flight.dir === 1 ? fanAng : 0;

        const lift = 4 * easeT * (1 - easeT); // 0..1 parabolic height
        const curX = fromX + (toX - fromX) * easeT;
        const curY = fromY + (toY - fromY) * easeT - lift * 44;
        const curAng = fromAng + (toAng - fromAng) * easeT + (this.flight.dir === 1 ? -0.05 : 0.05) * lift;
        const scaleX = 1 - 0.14 * Math.sin(easeT * Math.PI);

        const sheetCanvas = this.paginator.getPageCanvas(idx, this.theme, this.dpr);

        // Dynamic shadow on desk proportional to lift
        ctx.save();
        ctx.translate(curX + lift * 18, curY + lift * 28);
        ctx.rotate(curAng);
        ctx.scale(scaleX, 1);
        ctx.fillStyle = `rgba(0,0,0,${(0.18 + 0.18 * lift).toFixed(3)})`;
        ctx.shadowColor = 'rgba(0,0,0,0.45)';
        ctx.shadowBlur = 14 + lift * 24;
        ctx.fillRect(-this.pageW * 0.5, -this.pageH * 0.5, this.pageW, this.pageH);
        ctx.restore();

        // Aerodynamic curved sheet rendered in 14 vertical slices
        const slices = 14;
        const sliceW = this.pageW / slices;
        ctx.save();
        ctx.translate(curX, curY);
        ctx.rotate(curAng);

        for (let i = 0; i < slices; i++) {
            const u = (i + 0.5) / slices;
            const bendY = Math.sin(u * Math.PI) * 10 * lift;
            const destX = (-this.pageW * 0.5 + i * sliceW) * scaleX;
            const destW = sliceW * scaleX + 0.7;
            const destY = -this.pageH * 0.5 - bendY;

            if (sheetCanvas) {
                const srcW = sheetCanvas.width / slices;
                ctx.drawImage(
                    sheetCanvas,
                    i * srcW,
                    0,
                    srcW,
                    sheetCanvas.height,
                    destX,
                    destY,
                    destW,
                    this.pageH
                );
            } else {
                ctx.fillStyle = this.theme.pageBg;
                ctx.fillRect(destX, destY, destW, this.pageH);
            }
        }
        ctx.restore();
    }

    destroy() {
        this.sel.cancelTouchLongPress();
        if (this._prewarmTimer) {
            clearTimeout(this._prewarmTimer);
            this._prewarmTimer = null;
        }
        this._flightBgCanvas = null;
        this._flightBgKey = null;
        if (this.canvas) {
            this.canvas.style.cursor = 'default';
        }
        this.canvas = null;
        this.ctx = null;
        this.paginator = null;
    }
}
