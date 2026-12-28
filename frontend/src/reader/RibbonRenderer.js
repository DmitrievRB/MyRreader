import { drawSceneBackground } from './theme.js';
import { SelectionController } from './SelectionHelper.js';

export class RibbonRenderer {
    constructor() {
        this.canvas = null;
        this.ctx = null;
        this.paginator = null;
        this.theme = null;
        this.callbacks = {};
        this.width = 0;
        this.height = 0;
        this.dpr = 1;
        this.pageW = 720;
        this.pageH = 720;

        this.scrollY = 0;
        this.velocityY = 0;
        this.targetScrollY = null;

        this.dragging = false;
        this.dragStartY = 0;
        this.dragLastY = 0;
        this.dragMoved = false;
        this.dragVy = 0;

        this.readingRuler = false;
        this.rulerY = 260;
        this.targetRulerY = 260;
        this.bandHeight = 76;

        this._lastReportedPage = 0;
        this._lastReportAt = 0;
        this._dirty = true;
        this.sel = new SelectionController();
        this._hadSelectionOnDown = false;
    }

    mount(canvas, paginator, theme, callbacks = {}) {
        this.canvas = canvas;
        this.ctx = canvas.getContext('2d');
        this.paginator = paginator;
        this.theme = theme;
        this.callbacks = callbacks;
        this._dirty = true;
    }

    setTheme(theme) {
        this.theme = theme;
        this._dirty = true;
    }

    setReadingRuler(enabled) {
        this.readingRuler = !!enabled;
        this._dirty = true;
    }

    onResize(width, height, dpr) {
        this.width = width;
        this.height = height;
        this.dpr = dpr || 1;
        this.targetRulerY = Math.round(height * 0.45);
        this.rulerY = this.targetRulerY;
        this._dirty = true;
    }

    getPageLayout(width, height, settings = {}) {
        const isMobileViewport = width < 680;
        const pageW = isMobileViewport
            ? Math.max(240, Math.floor(width))
            : Math.min(Math.max(620, Math.min(820, settings.columnWidth || 720)), Math.max(320, width - 48));
        const pageH = isMobileViewport
            ? Math.max(360, Math.floor(height * 0.92))
            : Math.max(520, Math.round(height * 0.88));
        const paddingX = isMobileViewport
            ? Math.max(20, Math.round(pageW * 0.058))
            : Math.max(32, Math.round(pageW * 0.08));

        const fontSize = settings.fontSize || 18;
        const lineHeight = settings.lineHeight || 1.65;
        this.bandHeight = Math.round(fontSize * lineHeight * 2.6);

        this.pageW = pageW;
        this.pageH = pageH;

        return {
            pageW,
            pageH,
            paddingTop: isMobileViewport ? 44 : 34,
            paddingBottom: 30,
            paddingX,
            showHeader: false,
            showFooter: false,
        };
    }

    _maxScroll() {
        const total = this.paginator ? this.paginator.getPageCount() : 1;
        return Math.max(0, total * this.pageH - this.height);
    }

    getCurrentPageIndex() {
        const total = this.paginator ? this.paginator.getPageCount() : 1;
        const idx = Math.floor((this.scrollY + this.height * 0.22) / Math.max(1, this.pageH));
        return Math.max(0, Math.min(total - 1, idx));
    }

    getVisiblePageIndices() {
        const total = this.paginator ? this.paginator.getPageCount() : 0;
        if (total <= 0 || this.pageH <= 0) return [];
        const firstVisible = Math.max(0, Math.floor(this.scrollY / this.pageH));
        const lastVisible = Math.min(total - 1, Math.floor((this.scrollY + this.height) / this.pageH));
        const out = [];
        for (let i = firstVisible; i <= lastVisible; i++) {
            out.push(i);
        }
        return out;
    }

    getStatusLabel() {
        const total = this.paginator ? this.paginator.getPageCount() : 1;
        return `Стр. ${this.getCurrentPageIndex() + 1} / ${total}`;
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
        const clamped = Math.max(0, Math.min(total - 1, index || 0));
        this.velocityY = 0;
        this.targetScrollY = null;
        if (this.sel.clearSelection()) {
            this.callbacks.onSelectionClear?.();
        }
        this.scrollY = Math.min(this._maxScroll(), clamped * this.pageH);
        this._lastReportedPage = this.getCurrentPageIndex();
        this._dirty = true;
    }

    nextPage() {
        const maxS = this._maxScroll();
        if (this.sel.clearSelection()) {
            this.callbacks.onSelectionClear?.();
        }
        if (this.scrollY >= maxS - 4) {
            if (typeof this.callbacks.onChapterEdge === 'function') {
                this.callbacks.onChapterEdge(1);
            }
            return;
        }
        const step = Math.max(180, Math.round(this.height * 0.85));
        this.velocityY = 0;
        this.targetScrollY = Math.min(maxS, (this.targetScrollY ?? this.scrollY) + step);
        this._dirty = true;
    }

    prevPage() {
        if (this.sel.clearSelection()) {
            this.callbacks.onSelectionClear?.();
        }
        if (this.scrollY <= 4) {
            if (typeof this.callbacks.onChapterEdge === 'function') {
                this.callbacks.onChapterEdge(-1);
            }
            return;
        }
        const step = Math.max(180, Math.round(this.height * 0.85));
        this.velocityY = 0;
        this.targetScrollY = Math.max(0, (this.targetScrollY ?? this.scrollY) - step);
        this._dirty = true;
    }

    scrollBy(dy) {
        const maxS = this._maxScroll();
        this.velocityY = 0;
        this.targetScrollY = Math.max(0, Math.min(maxS, (this.targetScrollY ?? this.scrollY) + dy));
        this._dirty = true;
    }

    _canvasCoords(e) {
        const rect = this.canvas.getBoundingClientRect();
        return { x: e.clientX - rect.left, y: e.clientY - rect.top };
    }

    _galleyLeft() {
        return Math.round((this.width - this.pageW) / 2);
    }

    _pageSlots() {
        const galleyX = this._galleyLeft();
        const total = this.paginator ? this.paginator.getPageCount() : 1;
        const firstVisible = Math.max(0, Math.floor(this.scrollY / Math.max(1, this.pageH)));
        const lastVisible = Math.min(total - 1, Math.floor((this.scrollY + this.height) / Math.max(1, this.pageH)));
        const slots = [];
        for (let i = firstVisible; i <= lastVisible; i++) {
            slots.push({ pageIdx: i, x: galleyX, y: Math.round(i * this.pageH - this.scrollY) });
        }
        return slots;
    }

    _hitTestAtCanvas(x, y) {
        const galleyX = this._galleyLeft();
        if (!this.paginator || x < galleyX || x > galleyX + this.pageW) return null;
        const total = this.paginator.getPageCount();
        const docY = this.scrollY + y;
        const pageIdx = Math.max(0, Math.min(total - 1, Math.floor(docY / Math.max(1, this.pageH))));
        const localY = docY - pageIdx * this.pageH;
        return { pageIdx, localX: x - galleyX, localY };
    }

    _resolveCharAt(x, y) {
        if (!this.paginator) return null;
        const galleyX = this._galleyLeft();
        const total = this.paginator.getPageCount();
        const clampedY = Math.max(0, Math.min(this.height, y));
        const docY = this.scrollY + clampedY;
        const pageIdx = Math.max(0, Math.min(total - 1, Math.floor(docY / Math.max(1, this.pageH))));
        const localY = docY - pageIdx * this.pageH;
        const hit = this.paginator.hitTestPosition(pageIdx, x - galleyX, localY);
        return hit ? hit.charOffset : null;
    }

    onPointerDown(e) {
        if (e.pointerType === 'mouse' && e.button !== 0) return;
        const { x, y } = this._canvasCoords(e);
        this._hadSelectionOnDown = false;

        if (e.pointerType === 'touch') {
            if (this.sel.hasSelection() && this.paginator) {
                const handleHit = this.sel.hitTestTouchHandle(
                    this.paginator,
                    this._pageSlots(),
                    x,
                    y,
                    this.height
                );
                if (handleHit && this.sel.startHandleDrag(handleHit)) {
                    this.dragging = false;
                    this.velocityY = 0;
                    this.targetScrollY = null;
                    this._dirty = true;
                    return;
                }
                this._hadSelectionOnDown = true;
            }
        } else if (this.paginator) {
            const loc = this._hitTestAtCanvas(x, y);
            if (loc) {
                const fn = this.paginator.hitTestFootnote(loc.pageIdx, loc.localX, loc.localY);
                if (!fn) {
                    const hit = this.paginator.hitTestPosition(loc.pageIdx, loc.localX, loc.localY);
                    if (hit && hit.exact) {
                        this.sel.startPending(hit.charOffset, x, y);
                        this.dragStartY = y;
                        this.dragLastY = y;
                        this.dragMoved = false;
                        return;
                    }
                }
            }
        }

        this.dragging = true;
        this.dragStartY = y;
        this.dragLastY = y;
        this.dragMoved = false;
        this.dragVy = 0;
        this.velocityY = 0;
        this.targetScrollY = null;
        if (e.pointerType !== 'touch') {
            this.canvas.style.cursor = 'grabbing';
        }

        if (e.pointerType === 'touch' && !this._hadSelectionOnDown && this.paginator) {
            this.sel.startTouchLongPress(x, y, (sx, sy) => {
                if (!this.dragging || this.dragMoved || !this.paginator) return;
                const loc = this._hitTestAtCanvas(sx, sy);
                if (!loc) return;
                const fn = this.paginator.hitTestFootnote(loc.pageIdx, loc.localX, loc.localY);
                if (fn) return;
                const word = this.paginator.hitTestWord(loc.pageIdx, loc.localX, loc.localY);
                if (!word) return;
                if (this.sel.activateWordTouch(word)) {
                    this.dragging = false;
                    this.dragMoved = false;
                    this.dragVy = 0;
                    this.velocityY = 0;
                    this._dirty = true;
                    this.callbacks.onSelectionHaptic?.();
                    this.callbacks.onNeedRender?.();
                }
            });
        }
    }

    onPointerMove(e) {
        const { x, y } = this._canvasCoords(e);
        this.targetRulerY = Math.max(24, Math.min(this.height - 24, y));
        if (this.readingRuler) {
            this._dirty = true;
        }

        if (this.sel.isTouchActive()) {
            if (this.sel.updateTouchDrag(x, y, (px, py) => this._resolveCharAt(px, py))) {
                this._dirty = true;
            }
            return;
        }

        if (this.sel.hasTouchPending() && this.sel.hasMovedBeyondTouchSlop(x, y)) {
            this.sel.cancelTouchLongPress();
        }

        if (this.sel.hasPending() || this.sel.isDragging()) {
            const updated = this.sel.updateDrag(x, y, (px, py) => this._resolveCharAt(px, py));
            if (updated) {
                this.canvas.style.cursor = 'text';
                this._dirty = true;
                return;
            }
        }

        if (this.dragging) {
            const dy = y - this.dragLastY;
            if (Math.abs(y - this.dragStartY) > 6) {
                this.dragMoved = true;
                this.sel.cancelTouchLongPress();
                if (this._hadSelectionOnDown) {
                    this._hadSelectionOnDown = false;
                    if (this.sel.clearSelection()) {
                        this.callbacks.onSelectionClear?.();
                    }
                }
            }
            this.dragVy = -dy * 52;
            this.scrollY = Math.max(0, Math.min(this._maxScroll(), this.scrollY - dy));
            this.dragLastY = y;
            this._dirty = true;
            this._maybeNotifyPageChange();
            return;
        }

        const fn = this._hitTestFootnoteAt(x, y);
        const ann = fn ? null : this._hitTestAnnotationAt(x, y);
        const vocab = fn || ann ? null : this._hitTestVocabAt(x, y);
        if (fn || ann || vocab) {
            this.canvas.style.cursor = 'pointer';
        } else {
            const loc = this._hitTestAtCanvas(x, y);
            const hit = loc && this.paginator ? this.paginator.hitTestPosition(loc.pageIdx, loc.localX, loc.localY) : null;
            this.canvas.style.cursor = hit && hit.exact ? 'text' : 'default';
        }
    }

    onPointerCancel() {
        this.sel.cancelTouchLongPress();
        this._hadSelectionOnDown = false;
        if (this.sel.isTouchActive()) {
            const res = this.sel.finishTouchSelection(this.paginator, this._pageSlots(), this.canvas);
            this._dirty = true;
            if (res.payload) {
                this.callbacks.onSelectionComplete?.(res.payload);
            } else {
                this.callbacks.onSelectionClear?.();
            }
            return;
        }
        if (this.dragging) {
            this.dragging = false;
            this.canvas.style.cursor = 'default';
        }
    }

    onPointerUp(e) {
        const { x, y } = this._canvasCoords(e);
        this.sel.cancelTouchLongPress();

        if (this.sel.isTouchActive()) {
            const res = this.sel.finishTouchSelection(this.paginator, this._pageSlots(), this.canvas);
            this._dirty = true;
            if (res.payload) {
                this.callbacks.onSelectionComplete?.(res.payload);
            } else {
                this.callbacks.onSelectionClear?.();
            }
            return;
        }

        if (this.sel.isDragging()) {
            const res = this.sel.finishDrag(this.paginator, this._pageSlots(), this.canvas);
            this._dirty = true;
            if (res.payload) {
                this.callbacks.onSelectionComplete?.(res.payload);
            } else {
                this.callbacks.onSelectionClear?.();
            }
            return;
        }
        this.sel.pending = null;

        const hadSel = this._hadSelectionOnDown;
        this._hadSelectionOnDown = false;

        if (this.dragging) {
            this.dragging = false;
            this.canvas.style.cursor = 'default';
            if (this.dragMoved) {
                this.velocityY = Math.max(-2400, Math.min(2400, this.dragVy));
                this._dirty = true;
                return;
            }
        }

        if (hadSel || this.sel.clearSelection()) {
            this._dirty = true;
            this.callbacks.onSelectionClear?.();
            return;
        }

        const fn = this._hitTestFootnoteAt(x, y);
        if (fn && typeof this.callbacks.onFootnoteClick === 'function') {
            this.callbacks.onFootnoteClick(fn.noteId, e.clientX, e.clientY);
            return;
        }
        const ann = this._hitTestAnnotationAt(x, y);
        if (ann && typeof this.callbacks.onAnnotationClick === 'function') {
            this.callbacks.onAnnotationClick(ann, e.clientX, e.clientY);
            return;
        }
        const vocab = this._hitTestVocabAt(x, y);
        if (vocab && typeof this.callbacks.onVocabClick === 'function') {
            this.callbacks.onVocabClick(vocab, e.clientX, e.clientY);
            return;
        }
        if (typeof this.callbacks.onToggleChrome === 'function') {
            this.callbacks.onToggleChrome();
        }
    }

    onDoubleClick(e) {
        const { x, y } = this._canvasCoords(e);
        const loc = this._hitTestAtCanvas(x, y);
        if (!loc || !this.paginator) return;
        const word = this.paginator.hitTestWord(loc.pageIdx, loc.localX, loc.localY);
        if (!word) return;
        const payload = this.sel.selectRange(this.paginator, word.startChar, word.endChar, this._pageSlots(), this.canvas);
        this._dirty = true;
        if (payload) {
            this.callbacks.onSelectionComplete?.(payload);
        }
    }

    onPointerLeave() {
        if (this.sel.isDragging()) {
            const res = this.sel.finishDrag(this.paginator, this._pageSlots(), this.canvas);
            this._dirty = true;
            if (res.payload) {
                this.callbacks.onSelectionComplete?.(res.payload);
            }
        }
        this.sel.pending = null;
        if (this.dragging) {
            this.dragging = false;
            this.canvas.style.cursor = 'default';
        }
    }

    _hitTestFootnoteAt(x, y) {
        const loc = this._hitTestAtCanvas(x, y);
        if (!loc || !this.paginator) return null;
        return this.paginator.hitTestFootnote(loc.pageIdx, loc.localX, loc.localY);
    }

    _hitTestAnnotationAt(x, y) {
        const loc = this._hitTestAtCanvas(x, y);
        if (!loc || !this.paginator) return null;
        return this.paginator.hitTestAnnotation(loc.pageIdx, loc.localX, loc.localY);
    }

    _hitTestVocabAt(x, y) {
        const loc = this._hitTestAtCanvas(x, y);
        if (!loc || !this.paginator || typeof this.paginator.hitTestVocab !== 'function') return null;
        return this.paginator.hitTestVocab(loc.pageIdx, loc.localX, loc.localY);
    }

    onWheel(e) {
        e.preventDefault();
        this.targetScrollY = null;
        const delta = Math.abs(e.deltaY) >= Math.abs(e.deltaX) ? e.deltaY : e.deltaX;
        this.velocityY = Math.max(-2800, Math.min(2800, this.velocityY + delta * 6.8));
        this._dirty = true;
    }

    _maybeNotifyPageChange() {
        const cur = this.getCurrentPageIndex();
        const now = performance.now();
        if (cur !== this._lastReportedPage || now - this._lastReportAt > 250) {
            this._lastReportedPage = cur;
            this._lastReportAt = now;
            if (typeof this.callbacks.onPageChange === 'function') {
                this.callbacks.onPageChange(cur);
            }
        }
    }

    render(dt) {
        if (!this.ctx || !this.paginator || !this.theme || this.width <= 0 || this.height <= 0) return;

        const maxS = this._maxScroll();

        // Smooth scroll target (PgUp / PgDn / Arrows)
        if (this.targetScrollY !== null) {
            const diff = this.targetScrollY - this.scrollY;
            if (Math.abs(diff) < 0.8) {
                this.scrollY = this.targetScrollY;
                this.targetScrollY = null;
            } else {
                this.scrollY += diff * Math.min(1, dt * 14);
            }
            this._dirty = true;
            this._maybeNotifyPageChange();
        }

        // Inertial wheel/drag scrolling
        if (Math.abs(this.velocityY) > 1.5 && !this.dragging) {
            this.scrollY += this.velocityY * dt;
            if (this.scrollY < 0) {
                this.scrollY = 0;
                this.velocityY = 0;
            } else if (this.scrollY > maxS) {
                this.scrollY = maxS;
                this.velocityY = 0;
            } else {
                this.velocityY *= Math.exp(-8.5 * dt);
            }
            this._dirty = true;
            this._maybeNotifyPageChange();
        } else if (!this.dragging && this.targetScrollY === null) {
            this.velocityY = 0;
        }

        // Smooth ruler follow
        if (this.readingRuler && Math.abs(this.rulerY - this.targetRulerY) > 0.5) {
            this.rulerY += (this.targetRulerY - this.rulerY) * Math.min(1, dt * 22);
            this._dirty = true;
        }

        if (this.sel.isFlashActive()) {
            this._dirty = true;
        }

        if (!this._dirty) return;
        this._dirty = false;

        const ctx = this.ctx;
        ctx.save();
        ctx.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);

        drawSceneBackground(ctx, this.width, this.height, this.theme, () => {
            this._dirty = true;
            if (typeof this.callbacks.onNeedRender === 'function') {
                this.callbacks.onNeedRender();
            }
        });

        const galleyX = this._galleyLeft();
        const total = this.paginator.getPageCount();

        // Galley drop shadow
        ctx.save();
        ctx.shadowColor = 'rgba(0,0,0,0.48)';
        ctx.shadowBlur = 28;
        ctx.fillStyle = this.theme.pageBg;
        ctx.fillRect(galleyX, 0, this.pageW, this.height);
        ctx.restore();

        // Draw visible virtual pages
        const firstVisible = Math.max(0, Math.floor(this.scrollY / this.pageH));
        const lastVisible = Math.min(total - 1, Math.floor((this.scrollY + this.height) / this.pageH));

        for (let i = firstVisible; i <= lastVisible; i++) {
            const drawY = Math.round(i * this.pageH - this.scrollY);
            const pageCanvas = this.paginator.getPageCanvas(i, this.theme, this.dpr);
            if (pageCanvas) {
                ctx.drawImage(pageCanvas, galleyX, drawY, this.pageW, this.pageH);
            } else {
                ctx.fillStyle = this.theme.pageBg;
                ctx.fillRect(galleyX, drawY, this.pageW, this.pageH);
            }
            this.sel.drawPageOverlays(ctx, this.paginator, i, galleyX, drawY, this.theme, performance.now(), {
                viewportHeight: this.height,
            });

            // Perforation & page badge between pages
            if (i < total - 1) {
                const sepY = drawY + this.pageH;
                ctx.save();
                ctx.strokeStyle = this.theme.accent;
                ctx.globalAlpha = 0.32;
                ctx.lineWidth = 1;
                ctx.setLineDash([5, 5]);
                ctx.beginPath();
                ctx.moveTo(galleyX + 20, sepY);
                ctx.lineTo(galleyX + this.pageW - 20, sepY);
                ctx.stroke();

                ctx.setLineDash([]);
                ctx.globalAlpha = 0.78;
                ctx.font = '11px Georgia, serif';
                ctx.fillStyle = this.theme.metaColor;
                ctx.textAlign = 'right';
                ctx.textBaseline = 'middle';
                ctx.fillText(`стр. ${i + 1}`, galleyX + this.pageW - 14, sepY - 10);
                ctx.restore();
            }
        }

        // Subtle side border on galley
        ctx.save();
        ctx.strokeStyle = this.theme.isDark ? 'rgba(156,120,56,0.2)' : 'rgba(133,117,96,0.22)';
        ctx.lineWidth = 1;
        ctx.strokeRect(galleyX + 0.5, -1, this.pageW - 1, this.height + 2);
        ctx.restore();

        // Top & bottom depth vignette over galley
        const topV = ctx.createLinearGradient(0, 0, 0, 44);
        topV.addColorStop(0, this.theme.vignette);
        topV.addColorStop(1, 'rgba(0,0,0,0)');
        ctx.fillStyle = topV;
        ctx.fillRect(galleyX, 0, this.pageW, 44);

        const botV = ctx.createLinearGradient(0, this.height - 44, 0, this.height);
        botV.addColorStop(0, 'rgba(0,0,0,0)');
        botV.addColorStop(1, this.theme.vignette);
        ctx.fillStyle = botV;
        ctx.fillRect(galleyX, this.height - 44, this.pageW, 44);

        // Reading Ruler overlay
        if (this.readingRuler) {
            this._drawReadingRuler(ctx, galleyX);
        }

        ctx.restore();
    }

    _drawReadingRuler(ctx, galleyX) {
        const half = this.bandHeight * 0.5;
        const topY = Math.max(0, this.rulerY - half);
        const botY = Math.min(this.height, this.rulerY + half);

        ctx.save();
        // Dim areas above and below the reading window
        ctx.fillStyle = this.theme.rulerTint;
        if (topY > 0) {
            ctx.fillRect(galleyX, 0, this.pageW, topY);
        }
        if (botY < this.height) {
            ctx.fillRect(galleyX, botY, this.pageW, this.height - botY);
        }

        // Warm highlight band
        ctx.fillStyle = this.theme.rulerBand;
        ctx.fillRect(galleyX, topY, this.pageW, botY - topY);

        // Gold/copper guide lines
        ctx.strokeStyle = this.theme.accentBright;
        ctx.globalAlpha = 0.72;
        ctx.lineWidth = 1.25;
        ctx.beginPath();
        ctx.moveTo(galleyX, topY);
        ctx.lineTo(galleyX + this.pageW, topY);
        ctx.moveTo(galleyX, botY);
        ctx.lineTo(galleyX + this.pageW, botY);
        ctx.stroke();

        // Decorative brass notches on galley edges
        ctx.fillStyle = this.theme.accentBright;
        ctx.globalAlpha = 0.9;
        ctx.fillRect(galleyX - 4, topY - 2, 6, 4);
        ctx.fillRect(galleyX + this.pageW - 2, topY - 2, 6, 4);
        ctx.fillRect(galleyX - 4, botY - 2, 6, 4);
        ctx.fillRect(galleyX + this.pageW - 2, botY - 2, 6, 4);
        ctx.restore();
    }

    isDirty() {
        return (
            this._dirty ||
            this.sel.isFlashActive() ||
            this.targetScrollY !== null ||
            Math.abs(this.velocityY) > 1.5 ||
            (this.readingRuler && Math.abs(this.rulerY - this.targetRulerY) > 0.5)
        );
    }

    destroy() {
        this.sel.cancelTouchLongPress();
        if (this.canvas) {
            this.canvas.style.cursor = 'default';
        }
        this.canvas = null;
        this.ctx = null;
        this.paginator = null;
    }
}
