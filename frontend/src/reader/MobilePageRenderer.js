import { drawSceneBackground } from './theme.js';
import { SelectionController } from './SelectionHelper.js';

export class MobilePageRenderer {
    constructor() {
        this.canvas = null;
        this.ctx = null;
        this.paginator = null;
        this.theme = null;
        this.callbacks = {};
        this.width = 0;
        this.height = 0;
        this.dpr = 1;
        this.pageW = 360;
        this.pageH = 640;
        this.pageIdx = 0;

        this.pageMode = 'spread'; // 'spread' (перелистывание) | 'desk' / 'slide' (слайд)

        this.slide = {
            active: false,
            dir: 1, // +1 next, -1 prev
            offsetX: 0,
            targetX: 0,
            dragging: false,
            startX: 0,
            startY: 0,
            lastX: 0,
            lastTs: 0,
            vx: 0, // px/sec
            moved: false,
        };

        this.anim = {
            active: false,
            fromX: 0,
            toX: 0,
            elapsed: 0,
            duration: 0.25,
            dir: 1,
        };

        this._prewarmTimer = null;
        this._dirty = true;
        this.sel = new SelectionController();
        this._hadSelectionOnDown = false;
    }

    destroy() {
        this._clearPrewarm();
        this.sel.cancelTouchLongPress();
    }

    _clearPrewarm() {
        if (this._prewarmTimer !== null) {
            clearTimeout(this._prewarmTimer);
            this._prewarmTimer = null;
        }
    }

    _schedulePrewarm() {
        this._clearPrewarm();
        if (!this.paginator || !this.theme) return;
        const pageIdx = this.pageIdx;
        const total = this.paginator.getPageCount();
        this._prewarmTimer = setTimeout(() => {
            this._prewarmTimer = null;
            if (!this.paginator || !this.theme || this.slide.dragging || this.anim.active) return;
            if (pageIdx + 1 < total) {
                this.paginator.getPageCanvas(pageIdx + 1, this.theme, this.dpr);
            }
            if (pageIdx - 1 >= 0) {
                this.paginator.getPageCanvas(pageIdx - 1, this.theme, this.dpr);
            }
        }, 35);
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

    setPageMode(mode) {
        this.pageMode = mode === 'desk' || mode === 'slide' ? 'slide' : 'spread';
        this._dirty = true;
    }

    onResize(width, height, dpr) {
        this.width = width;
        this.height = height;
        this.dpr = dpr || 1;
        this._dirty = true;
    }

    getPageLayout(width, height, settings = {}) {
        const pageW = Math.max(240, Math.floor(width));
        const pageH = Math.max(320, Math.floor(height));

        this.pageW = pageW;
        this.pageH = pageH;

        return {
            pageW,
            pageH,
            paddingTop: 46,
            paddingBottom: 40,
            paddingX: Math.max(22, Math.round(pageW * 0.058)),
            showHeader: true,
            showFooter: true,
            showClock: true,
            useFlourishes: true,
        };
    }

    getCurrentPageIndex() {
        return this.pageIdx;
    }

    getVisiblePageIndices() {
        return [this.pageIdx];
    }

    getStatusLabel() {
        const total = this.paginator ? this.paginator.getPageCount() : 1;
        return `Стр. ${this.pageIdx + 1} / ${total}`;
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
        this._clearPrewarm();
        const total = this.paginator ? this.paginator.getPageCount() : 1;
        this.pageIdx = Math.max(0, Math.min(total - 1, index || 0));
        this.slide.active = false;
        this.slide.dragging = false;
        this.slide.offsetX = 0;
        this.anim.active = false;
        this._hadSelectionOnDown = false;
        if (this.sel.clearSelection()) {
            this.callbacks.onSelectionClear?.();
        }
        this._dirty = true;
        this._schedulePrewarm();
    }

    _commitAnimation() {
        if (!this.anim.active) return;
        const target = this.anim.toX;
        const dir = this.anim.dir;
        this.anim.active = false;
        this.slide.active = false;
        this.slide.offsetX = 0;
        if (target !== 0) {
            const total = this.paginator ? this.paginator.getPageCount() : 1;
            this.pageIdx = Math.max(0, Math.min(total - 1, this.pageIdx + dir));
            if (typeof this.callbacks.onPageChange === 'function') {
                this.callbacks.onPageChange(this.pageIdx);
            }
        }
        this._dirty = true;
        this._schedulePrewarm();
    }

    _startAnimation(toX, dir, flickSpeedPxPerSec = 0) {
        const w = Math.max(240, this.width || this.pageW || 360);
        const fromX = this.slide.offsetX;
        const remain = Math.abs(toX - fromX);
        const baseDur = this.pageMode === 'slide' ? 0.24 : 0.30;
        const distFactor = Math.max(0.35, Math.min(1, remain / w));
        const speedBoost = flickSpeedPxPerSec > 400
            ? Math.max(0.55, 1 - Math.min(0.45, (flickSpeedPxPerSec - 400) / 2400))
            : 1;
        const duration = Math.max(0.11, baseDur * distFactor * speedBoost);

        this.anim = {
            active: true,
            fromX,
            toX,
            elapsed: 0,
            duration,
            dir,
        };
        this.slide.active = true;
        this.slide.targetX = toX;
        this.slide.dir = dir;
        this._dirty = true;
    }

    nextPage() {
        if (this.anim.active) {
            this._commitAnimation();
        }
        if (this.sel.clearSelection()) {
            this.callbacks.onSelectionClear?.();
        }
        const total = this.paginator ? this.paginator.getPageCount() : 1;
        if (this.pageIdx >= total - 1) {
            if (typeof this.callbacks.onChapterEdge === 'function') {
                this.callbacks.onChapterEdge(1);
            }
            return;
        }

        this._clearPrewarm();
        this.slide.offsetX = -4;
        this.slide.dragging = false;
        this.slide.moved = true;
        this._startAnimation(-this.width, 1, 600);
    }

    prevPage() {
        if (this.anim.active) {
            this._commitAnimation();
        }
        if (this.sel.clearSelection()) {
            this.callbacks.onSelectionClear?.();
        }
        if (this.pageIdx <= 0) {
            if (typeof this.callbacks.onChapterEdge === 'function') {
                this.callbacks.onChapterEdge(-1);
            }
            return;
        }

        this._clearPrewarm();
        this.slide.offsetX = 4;
        this.slide.dragging = false;
        this.slide.moved = true;
        this._startAnimation(this.width, -1, 600);
    }

    _pageBounds() {
        return { left: 0, top: 0 };
    }

    _pageSlots() {
        const { left, top } = this._pageBounds();
        return [{ pageIdx: this.pageIdx, x: left, y: top }];
    }

    _resolveCharAt(x, y) {
        if (!this.paginator) return null;
        const { left, top } = this._pageBounds();
        const hit = this.paginator.hitTestPosition(this.pageIdx, x - left, y - top);
        return hit ? hit.charOffset : null;
    }

    onPointerDown(x, y) {
        if (this.anim.active && !this.slide.dragging) {
            this._commitAnimation();
        }
        this._clearPrewarm();
        this._hadSelectionOnDown = false;

        if (this.sel.hasSelection() && this.paginator) {
            const handleHit = this.sel.hitTestTouchHandle(
                this.paginator,
                this._pageSlots(),
                x,
                y,
                this.height
            );
            if (handleHit && this.sel.startHandleDrag(handleHit)) {
                this.slide.dragging = false;
                this.slide.active = false;
                this._dirty = true;
                return;
            }
            this._hadSelectionOnDown = true;
        }

        const now = typeof performance !== 'undefined' ? performance.now() : Date.now();
        this.slide = {
            active: false,
            dir: 0,
            offsetX: 0,
            targetX: 0,
            dragging: true,
            startX: x,
            startY: y,
            lastX: x,
            lastTs: now,
            vx: 0,
            moved: false,
        };

        if (!this._hadSelectionOnDown && this.paginator) {
            this.sel.startTouchLongPress(x, y, (sx, sy) => {
                if (!this.paginator || !this.slide.dragging || this.slide.moved) return;
                const { left, top } = this._pageBounds();
                const fn = this.paginator.hitTestFootnote(this.pageIdx, sx - left, sy - top);
                if (fn) return;
                const word = this.paginator.hitTestWord(this.pageIdx, sx - left, sy - top);
                if (!word) return;
                if (this.sel.activateWordTouch(word)) {
                    this.slide.dragging = false;
                    this.slide.active = false;
                    this.slide.offsetX = 0;
                    this.slide.moved = false;
                    this._dirty = true;
                    this.callbacks.onSelectionHaptic?.();
                    this.callbacks.onNeedRender?.();
                }
            });
        }
    }

    onPointerMove(x, y) {
        if (this.sel.isTouchActive()) {
            if (this.sel.updateTouchDrag(x, y, (px, py) => this._resolveCharAt(px, py))) {
                this._dirty = true;
            }
            return;
        }

        if (this.sel.hasTouchPending() && this.sel.hasMovedBeyondTouchSlop(x, y)) {
            this.sel.cancelTouchLongPress();
        }

        if (!this.slide.dragging) return;
        const dx = x - this.slide.startX;
        const dy = y - this.slide.startY;
        if (!this.slide.moved && Math.hypot(dx, dy) > 9) {
            this.slide.moved = true;
            this.sel.cancelTouchLongPress();
            if (this._hadSelectionOnDown) {
                this._hadSelectionOnDown = false;
                if (this.sel.clearSelection()) {
                    this.callbacks.onSelectionClear?.();
                }
            }
        }
        if (!this.slide.moved) return;

        const now = typeof performance !== 'undefined' ? performance.now() : Date.now();
        const dtSec = Math.max(0.004, (now - this.slide.lastTs) / 1000);
        const instantVx = (x - this.slide.lastX) / dtSec;
        this.slide.vx = this.slide.vx * 0.45 + instantVx * 0.55;
        this.slide.lastX = x;
        this.slide.lastTs = now;

        const total = this.paginator ? this.paginator.getPageCount() : 1;
        let clampedDx = dx;
        if ((dx > 0 && this.pageIdx <= 0) || (dx < 0 && this.pageIdx >= total - 1)) {
            clampedDx = dx * 0.28; // elastic edge resistance
        }
        this.slide.offsetX = clampedDx;
        this.slide.dir = clampedDx < 0 ? 1 : -1;
        this.slide.active = true;
        this._dirty = true;
    }

    onPointerCancel() {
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
        if (this.slide.dragging) {
            this.slide.dragging = false;
            this._hadSelectionOnDown = false;
            this._startAnimation(0, this.slide.dir || 1, 0);
        }
    }

    onPointerUp(x, y) {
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

        if (!this.slide.dragging) return;
        const wasMoved = this.slide.moved;
        const dx = this.slide.offsetX;
        const vx = this.slide.vx;
        const hadSel = this._hadSelectionOnDown;
        this._hadSelectionOnDown = false;
        this.slide.dragging = false;

        if (!wasMoved) {
            this.slide.active = false;
            this.slide.offsetX = 0;

            if (hadSel && this.sel.clearSelection()) {
                this._dirty = true;
                this.callbacks.onSelectionClear?.();
                return;
            }

            const { left, top } = this._pageBounds();
            if (this.paginator) {
                const fn = this.paginator.hitTestFootnote(this.pageIdx, x - left, y - top);
                if (fn && typeof this.callbacks.onFootnoteClick === 'function') {
                    this.callbacks.onFootnoteClick(fn);
                    return;
                }
                const ann = this.paginator.hitTestAnnotation(this.pageIdx, x - left, y - top);
                if (ann && typeof this.callbacks.onAnnotationClick === 'function') {
                    this.callbacks.onAnnotationClick(ann, x, y);
                    return;
                }
                const vocab = typeof this.paginator.hitTestVocab === 'function'
                    ? this.paginator.hitTestVocab(this.pageIdx, x - left, y - top)
                    : null;
                if (vocab && typeof this.callbacks.onVocabClick === 'function') {
                    this.callbacks.onVocabClick(vocab, x, y);
                    return;
                }
            }

            if (x < this.width * 0.28) {
                this.prevPage();
            } else if (x > this.width * 0.72) {
                this.nextPage();
            } else if (typeof this.callbacks.onToggleChrome === 'function') {
                this.callbacks.onToggleChrome();
            }
            return;
        }

        const total = this.paginator ? this.paginator.getPageCount() : 1;
        const threshold = Math.min(72, this.width * 0.18);
        if ((dx < -threshold || vx < -280) && this.pageIdx < total - 1) {
            this._startAnimation(-this.width, 1, Math.abs(vx));
        } else if ((dx > threshold || vx > 280) && this.pageIdx > 0) {
            this._startAnimation(this.width, -1, Math.abs(vx));
        } else {
            // Check chapter edge swipe
            if ((dx < -threshold || vx < -320) && this.pageIdx >= total - 1 && typeof this.callbacks.onChapterEdge === 'function') {
                this.slide.active = false;
                this.slide.offsetX = 0;
                this._dirty = true;
                this.callbacks.onChapterEdge(1);
                return;
            }
            if ((dx > threshold || vx > 320) && this.pageIdx <= 0 && typeof this.callbacks.onChapterEdge === 'function') {
                this.slide.active = false;
                this.slide.offsetX = 0;
                this._dirty = true;
                this.callbacks.onChapterEdge(-1);
                return;
            }
            this._startAnimation(0, this.slide.dir, 0);
        }
    }

    update(dt) {
        if (!this.anim.active || this.slide.dragging) return;
        this.anim.elapsed += dt;
        const t = Math.min(1, this.anim.elapsed / Math.max(0.01, this.anim.duration));
        const ease = 1 - Math.pow(1 - t, 3); // easeOutCubic
        this.slide.offsetX = this.anim.fromX + (this.anim.toX - this.anim.fromX) * ease;
        this._dirty = true;

        if (t >= 1) {
            this._commitAnimation();
        }
    }

    render() {
        const ctx = this.ctx;
        if (!ctx || !this.theme) return;
        this._dirty = false;

        ctx.save();
        ctx.scale(this.dpr, this.dpr);

        if (this.pageW < this.width || this.pageH < this.height) {
            drawSceneBackground(ctx, this.width, this.height, this.theme, () => {
                this._dirty = true;
                if (typeof this.callbacks.onNeedRender === 'function') {
                    this.callbacks.onNeedRender();
                }
            });
        }

        const { left, top } = this._pageBounds();
        const total = this.paginator ? this.paginator.getPageCount() : 1;
        const curCanvas = this.paginator ? this.paginator.getPageCanvas(this.pageIdx, this.theme, this.dpr) : null;

        if (this.slide.active && Math.abs(this.slide.offsetX) > 0.5) {
            const goingNext = this.slide.offsetX < 0;
            const nextIdx = goingNext ? this.pageIdx + 1 : this.pageIdx - 1;
            const underCanvas = nextIdx >= 0 && nextIdx < total
                ? this.paginator.getPageCanvas(nextIdx, this.theme, this.dpr)
                : null;

            if (this.pageMode === 'slide') {
                if (underCanvas) {
                    const neighborX = goingNext
                        ? left + this.slide.offsetX + this.pageW
                        : left + this.slide.offsetX - this.pageW;
                    ctx.drawImage(underCanvas, neighborX, top, this.pageW, this.pageH);
                }
                if (curCanvas) {
                    const curX = left + this.slide.offsetX;
                    ctx.drawImage(curCanvas, curX, top, this.pageW, this.pageH);

                    const shadowW = 22;
                    if (goingNext) {
                        const sx = curX + this.pageW;
                        const sGrad = ctx.createLinearGradient(sx, 0, sx + shadowW, 0);
                        sGrad.addColorStop(0, 'rgba(0,0,0,0.22)');
                        sGrad.addColorStop(1, 'rgba(0,0,0,0)');
                        ctx.fillStyle = sGrad;
                        ctx.fillRect(sx, top, shadowW, this.pageH);
                    } else {
                        const sx = curX - shadowW;
                        const sGrad = ctx.createLinearGradient(sx, 0, curX, 0);
                        sGrad.addColorStop(0, 'rgba(0,0,0,0)');
                        sGrad.addColorStop(1, 'rgba(0,0,0,0.22)');
                        ctx.fillStyle = sGrad;
                        ctx.fillRect(sx, top, shadowW, this.pageH);
                    }
                }
            } else {
                this._renderPageCurl(ctx, left, top, curCanvas, underCanvas, goingNext);
            }
        } else if (curCanvas) {
            ctx.drawImage(curCanvas, left, top, this.pageW, this.pageH);
            this.sel.drawPageOverlays(
                ctx,
                this.paginator,
                this.pageIdx,
                left,
                top,
                this.theme,
                performance.now(),
                { viewportHeight: this.height }
            );
            this._schedulePrewarm();
        }

        ctx.restore();
    }

    _renderPageCurl(ctx, left, top, curCanvas, underCanvas, goingNext) {
        const w = this.pageW;
        const h = this.pageH;
        const p = Math.max(0, Math.min(1, Math.abs(this.slide.offsetX) / Math.max(1, w)));

        if (goingNext) {
            const foldX = left + w * (1 - p);

            // 1. Revealed next page on the right [foldX .. left + w]
            if (underCanvas) {
                ctx.save();
                ctx.beginPath();
                ctx.rect(foldX, top, Math.max(0, left + w - foldX), h);
                ctx.clip();
                ctx.drawImage(underCanvas, left, top, w, h);

                // Cast shadow from the lifted leaf onto the revealed page
                const shadowW = Math.min(left + w - foldX, 26 + 38 * Math.sin(p * Math.PI));
                if (shadowW > 1) {
                    const sGrad = ctx.createLinearGradient(foldX, 0, foldX + shadowW, 0);
                    const sAlpha = 0.28 * (1 - p * 0.65);
                    sGrad.addColorStop(0, `rgba(0,0,0,${sAlpha.toFixed(3)})`);
                    sGrad.addColorStop(1, 'rgba(0,0,0,0)');
                    ctx.fillStyle = sGrad;
                    ctx.fillRect(foldX, top, shadowW, h);
                }
                ctx.restore();
            }

            // 2. Remaining front of current page on the left [left .. foldX]
            if (curCanvas && foldX > left) {
                ctx.save();
                ctx.beginPath();
                ctx.rect(left, top, foldX - left, h);
                ctx.clip();
                ctx.drawImage(curCanvas, left, top, w, h);
                ctx.restore();
            }

            // 3. Curled back side of turning leaf to the left of foldX
            const rawCurlW = w * 0.34 * Math.sin(p * Math.PI) + w * 0.08 * p;
            const curlW = Math.min(foldX - left, Math.max(12, rawCurlW));
            if (curlW > 1 && foldX > left + 1) {
                const curlLeft = foldX - curlW;

                // Shadow cast onto the front page to the left of the curled edge
                const leftShadowW = Math.min(curlLeft - left, 18 + 20 * Math.sin(p * Math.PI));
                if (leftShadowW > 1) {
                    const lsGrad = ctx.createLinearGradient(curlLeft - leftShadowW, 0, curlLeft, 0);
                    lsGrad.addColorStop(0, 'rgba(0,0,0,0)');
                    lsGrad.addColorStop(1, `rgba(0,0,0,${(0.22 * Math.sin(p * Math.PI)).toFixed(3)})`);
                    ctx.fillStyle = lsGrad;
                    ctx.fillRect(curlLeft - leftShadowW, top, leftShadowW, h);
                }

                ctx.save();
                ctx.beginPath();
                ctx.rect(curlLeft, top, curlW, h);
                ctx.clip();

                // Paper base of the back of the leaf (opaque even when pageBg has alpha)
                ctx.fillStyle = this.theme.curlBackColor || this.theme.pageBgSolid || this.theme.pageBg;
                ctx.fillRect(curlLeft, top, curlW, h);

                // Faint mirrored bleed-through of the turning page
                if (curCanvas) {
                    ctx.save();
                    ctx.globalAlpha = 0.2;
                    ctx.translate(foldX + curlLeft, 0);
                    ctx.scale(-1, 1);
                    ctx.drawImage(curCanvas, left, top, w, h);
                    ctx.restore();
                }

                // Cylindrical shading + highlight crest on the curled leaf
                const cGrad = ctx.createLinearGradient(curlLeft, 0, foldX, 0);
                cGrad.addColorStop(0, 'rgba(0,0,0,0.16)');
                cGrad.addColorStop(0.28, 'rgba(255,255,255,0.22)');
                cGrad.addColorStop(0.68, 'rgba(0,0,0,0.03)');
                cGrad.addColorStop(1, 'rgba(0,0,0,0.24)');
                ctx.fillStyle = cGrad;
                ctx.fillRect(curlLeft, top, curlW, h);

                ctx.strokeStyle = 'rgba(0,0,0,0.18)';
                ctx.lineWidth = 1;
                ctx.beginPath();
                ctx.moveTo(curlLeft + 0.5, top);
                ctx.lineTo(curlLeft + 0.5, top + h);
                ctx.stroke();
                ctx.restore();
            }
        } else {
            // Turning back to previous page: previous page sweeps in from left to right
            const foldX = left + w * p;

            // 1. Current page remaining on the right [foldX .. left + w]
            if (curCanvas) {
                ctx.save();
                ctx.beginPath();
                ctx.rect(foldX, top, Math.max(0, left + w - foldX), h);
                ctx.clip();
                ctx.drawImage(curCanvas, left, top, w, h);

                const shadowW = Math.min(left + w - foldX, 24 + 34 * Math.sin(p * Math.PI));
                if (shadowW > 1) {
                    const sGrad = ctx.createLinearGradient(foldX, 0, foldX + shadowW, 0);
                    sGrad.addColorStop(0, `rgba(0,0,0,${(0.26 * (1 - p * 0.5)).toFixed(3)})`);
                    sGrad.addColorStop(1, 'rgba(0,0,0,0)');
                    ctx.fillStyle = sGrad;
                    ctx.fillRect(foldX, top, shadowW, h);
                }
                ctx.restore();
            }

            // 2. Revealed previous page on the left [left .. foldX]
            if (underCanvas && foldX > left) {
                ctx.save();
                ctx.beginPath();
                ctx.rect(left, top, foldX - left, h);
                ctx.clip();
                ctx.drawImage(underCanvas, left, top, w, h);
                ctx.restore();
            }

            // 3. Curled fold strip on the returning leaf
            const rawCurlW = w * 0.32 * Math.sin(p * Math.PI) + w * 0.06 * (1 - p);
            const curlW = Math.min(foldX - left, Math.max(10, rawCurlW));
            if (curlW > 1 && foldX > left + 1) {
                const curlLeft = foldX - curlW;
                ctx.save();
                ctx.beginPath();
                ctx.rect(curlLeft, top, curlW, h);
                ctx.clip();

                ctx.fillStyle = this.theme.curlBackColor || this.theme.pageBgSolid || this.theme.pageBg;
                ctx.fillRect(curlLeft, top, curlW, h);

                if (underCanvas) {
                    ctx.save();
                    ctx.globalAlpha = 0.2;
                    ctx.translate(foldX + curlLeft, 0);
                    ctx.scale(-1, 1);
                    ctx.drawImage(underCanvas, left, top, w, h);
                    ctx.restore();
                }

                const cGrad = ctx.createLinearGradient(curlLeft, 0, foldX, 0);
                cGrad.addColorStop(0, 'rgba(0,0,0,0.2)');
                cGrad.addColorStop(0.35, 'rgba(255,255,255,0.2)');
                cGrad.addColorStop(1, 'rgba(0,0,0,0.18)');
                ctx.fillStyle = cGrad;
                ctx.fillRect(curlLeft, top, curlW, h);
                ctx.restore();
            }
        }
    }

    isDirty() {
        return this._dirty || (this.anim.active && !this.slide.dragging) || this.sel.isFlashActive();
    }
}
