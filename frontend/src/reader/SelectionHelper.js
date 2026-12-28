export class SelectionController {
    constructor() {
        this.pending = null;
        this.selection = null;
        this.flash = null;
        this.touchPending = null;
        this.handleDrag = null;
        this.longPressDrag = null;
    }

    hasSelection() {
        return Boolean(this.selection && this.selection.endChar > this.selection.startChar);
    }

    hasPending() {
        return Boolean(this.pending);
    }

    isDragging() {
        return Boolean(this.selection && this.selection.dragging);
    }

    hasTouchPending() {
        return Boolean(this.touchPending);
    }

    isTouchActive() {
        return Boolean(this.handleDrag || this.longPressDrag);
    }

    cancelTouchLongPress() {
        if (this.touchPending && this.touchPending.timer !== null) {
            clearTimeout(this.touchPending.timer);
        }
        this.touchPending = null;
    }

    clearSelection() {
        this.cancelTouchLongPress();
        const had = this.hasSelection() || Boolean(this.pending) || this.isTouchActive();
        this.pending = null;
        this.selection = null;
        this.handleDrag = null;
        this.longPressDrag = null;
        return had;
    }

    startPending(anchorChar, x, y) {
        this.pending = {
            anchorChar,
            startX: x,
            startY: y,
        };
    }

    startTouchLongPress(x, y, onTrigger, delayMs = 390) {
        this.cancelTouchLongPress();
        const pendingState = {
            startX: x,
            startY: y,
            timer: null,
        };
        pendingState.timer = setTimeout(() => {
            if (this.touchPending !== pendingState) return;
            this.touchPending = null;
            if (typeof onTrigger === 'function') {
                onTrigger(pendingState.startX, pendingState.startY);
            }
        }, delayMs);
        this.touchPending = pendingState;
    }

    hasMovedBeyondTouchSlop(x, y, slopPx = 9) {
        if (!this.touchPending) return false;
        return Math.hypot(x - this.touchPending.startX, y - this.touchPending.startY) > slopPx;
    }

    activateWordTouch(word) {
        this.cancelTouchLongPress();
        this.pending = null;
        this.handleDrag = null;
        if (!word || word.endChar <= word.startChar) {
            this.longPressDrag = null;
            return false;
        }
        this.selection = {
            anchorChar: word.startChar,
            focusChar: word.endChar,
            startChar: word.startChar,
            endChar: word.endChar,
            dragging: false,
            touchHandles: true,
        };
        this.longPressDrag = {
            anchorStart: word.startChar,
            anchorEnd: word.endChar,
        };
        return true;
    }

    _buildHandlePoint(originX, originY, rect, side, viewportHeight = 800) {
        const sx = originX + (side === 'start' ? rect.x : rect.x + rect.w);
        const yTop = originY + rect.y;
        const yBot = originY + rect.y + rect.size + 4;
        const targetY = originY + rect.y + rect.size * 0.5;
        const offsetDir = side === 'start' ? -1 : 1;
        const flipUp = viewportHeight > 0 && yBot + 22 > viewportHeight && yTop - 18 >= 0;
        const hx = sx + offsetDir * 6;
        const hy = flipUp ? yTop - 9 : yBot + 9;
        return { side, sx, yTop, yBot, targetY, hx, hy, up: flipUp };
    }

    _getVisibleHandles(paginator, pageSlots, viewportHeight = 800) {
        if (!paginator || !this.hasSelection() || !Array.isArray(pageSlots)) return [];
        const s = this.selection.startChar;
        const e = this.selection.endChar;
        let firstSlotRect = null;
        let lastSlotRect = null;

        for (const slot of pageSlots) {
            if (!slot || slot.pageIdx < 0) continue;
            const rects = paginator.getRangeRectsOnPage(slot.pageIdx, s, e);
            if (!rects || rects.length === 0) continue;
            if (!firstSlotRect) {
                firstSlotRect = { slot, rect: rects[0] };
            }
            lastSlotRect = { slot, rect: rects[rects.length - 1] };
        }

        const out = [];
        if (firstSlotRect) {
            out.push(
                this._buildHandlePoint(
                    firstSlotRect.slot.x,
                    firstSlotRect.slot.y,
                    firstSlotRect.rect,
                    'start',
                    viewportHeight
                )
            );
        }
        if (lastSlotRect) {
            out.push(
                this._buildHandlePoint(
                    lastSlotRect.slot.x,
                    lastSlotRect.slot.y,
                    lastSlotRect.rect,
                    'end',
                    viewportHeight
                )
            );
        }
        return out;
    }

    hitTestTouchHandle(paginator, pageSlots, x, y, viewportHeight = 800, hitRadius = 28) {
        if (!this.hasSelection() || !this.selection.touchHandles) return null;
        const handles = this._getVisibleHandles(paginator, pageSlots, viewportHeight);
        let best = null;
        let bestDist = hitRadius;
        for (const h of handles) {
            const distKnob = Math.hypot(x - h.hx, y - h.hy);
            const distStem = Math.hypot(x - h.sx, y - h.targetY);
            const dist = Math.min(distKnob, distStem);
            if (dist <= bestDist) {
                bestDist = dist;
                best = {
                    mode: h.side === 'start' ? 'handle-start' : 'handle-end',
                    grabDx: h.sx - x,
                    grabDy: h.targetY - y,
                };
            }
        }
        return best;
    }

    startHandleDrag(handleHit) {
        if (!handleHit || !this.hasSelection()) return false;
        this.cancelTouchLongPress();
        this.longPressDrag = null;
        const fixedChar = handleHit.mode === 'handle-start' ? this.selection.endChar : this.selection.startChar;
        this.handleDrag = {
            mode: handleHit.mode,
            fixedChar,
            grabDx: handleHit.grabDx || 0,
            grabDy: handleHit.grabDy || 0,
        };
        return true;
    }

    updateTouchDrag(x, y, resolveCharFn) {
        if (this.handleDrag && this.selection) {
            const focus = resolveCharFn(x + this.handleDrag.grabDx, y + this.handleDrag.grabDy);
            if (typeof focus === 'number' && Number.isFinite(focus)) {
                const fixed = this.handleDrag.fixedChar;
                let s = Math.min(fixed, focus);
                let e = Math.max(fixed, focus);
                if (s === e) {
                    if (this.handleDrag.mode === 'handle-start') {
                        s = Math.max(0, fixed - 1);
                        e = fixed;
                    } else {
                        s = fixed;
                        e = fixed + 1;
                    }
                }
                this.selection.startChar = s;
                this.selection.endChar = e;
                this.selection.anchorChar = s;
                this.selection.focusChar = e;
            }
            return true;
        }

        if (this.longPressDrag && this.selection) {
            const focus = resolveCharFn(x, y);
            if (typeof focus === 'number' && Number.isFinite(focus)) {
                const { anchorStart, anchorEnd } = this.longPressDrag;
                if (focus >= anchorStart) {
                    this.selection.startChar = anchorStart;
                    this.selection.endChar = Math.max(anchorEnd, focus);
                } else {
                    this.selection.startChar = focus;
                    this.selection.endChar = anchorEnd;
                }
                this.selection.anchorChar = this.selection.startChar;
                this.selection.focusChar = this.selection.endChar;
            }
            return true;
        }

        return false;
    }

    finishTouchSelection(paginator, pageSlots, canvasEl) {
        this.cancelTouchLongPress();
        const wasTouch = this.isTouchActive();
        this.handleDrag = null;
        this.longPressDrag = null;
        if (!wasTouch || !this.hasSelection()) {
            return { handled: false, payload: null };
        }
        const trimmed = paginator.trimSelectionRange(this.selection.startChar, this.selection.endChar);
        if (!trimmed) {
            this.selection = null;
            return { handled: true, payload: null };
        }
        this.selection = {
            anchorChar: trimmed.startChar,
            focusChar: trimmed.endChar,
            startChar: trimmed.startChar,
            endChar: trimmed.endChar,
            dragging: false,
            touchHandles: true,
        };
        const clientRect = this.computeScreenRect(paginator, trimmed.startChar, trimmed.endChar, pageSlots, canvasEl);
        return {
            handled: true,
            payload: {
                startChar: trimmed.startChar,
                endChar: trimmed.endChar,
                text: trimmed.text,
                clientRect,
            },
        };
    }

    updateDrag(x, y, resolveCharFn) {
        if (this.pending && !this.isDragging()) {
            if (Math.hypot(x - this.pending.startX, y - this.pending.startY) <= 5) {
                return false;
            }
            const anchor = this.pending.anchorChar;
            this.selection = {
                anchorChar: anchor,
                focusChar: anchor,
                startChar: anchor,
                endChar: anchor,
                dragging: true,
                touchHandles: false,
            };
            this.pending = null;
        }

        if (!this.isDragging()) {
            return false;
        }

        const focusChar = resolveCharFn(x, y);
        if (typeof focusChar === 'number' && Number.isFinite(focusChar)) {
            this.selection.focusChar = focusChar;
            this.selection.startChar = Math.min(this.selection.anchorChar, focusChar);
            this.selection.endChar = Math.max(this.selection.anchorChar, focusChar);
        }
        return true;
    }

    finishDrag(paginator, pageSlots, canvasEl) {
        this.pending = null;
        if (!this.isDragging()) {
            return { handled: false, payload: null };
        }
        this.selection.dragging = false;
        const trimmed = paginator.trimSelectionRange(this.selection.startChar, this.selection.endChar);
        if (!trimmed) {
            this.selection = null;
            return { handled: true, payload: null };
        }
        this.selection.startChar = trimmed.startChar;
        this.selection.endChar = trimmed.endChar;
        const clientRect = this.computeScreenRect(paginator, trimmed.startChar, trimmed.endChar, pageSlots, canvasEl);
        return {
            handled: true,
            payload: {
                startChar: trimmed.startChar,
                endChar: trimmed.endChar,
                text: trimmed.text,
                clientRect,
            },
        };
    }

    selectRange(paginator, startChar, endChar, pageSlots, canvasEl, touchHandles = false) {
        this.pending = null;
        this.cancelTouchLongPress();
        const trimmed = paginator.trimSelectionRange(startChar, endChar);
        if (!trimmed) {
            this.selection = null;
            return null;
        }
        this.selection = {
            anchorChar: trimmed.startChar,
            focusChar: trimmed.endChar,
            startChar: trimmed.startChar,
            endChar: trimmed.endChar,
            dragging: false,
            touchHandles: Boolean(touchHandles),
        };
        const clientRect = this.computeScreenRect(paginator, trimmed.startChar, trimmed.endChar, pageSlots, canvasEl);
        return {
            startChar: trimmed.startChar,
            endChar: trimmed.endChar,
            text: trimmed.text,
            clientRect,
        };
    }

    triggerFlash(startChar, endChar, durationMs = 2200) {
        if (!Number.isFinite(startChar) || !Number.isFinite(endChar) || endChar <= startChar) return;
        this.flash = {
            startChar,
            endChar,
            startedAt: performance.now(),
            durationMs,
        };
    }

    isFlashActive(now = performance.now()) {
        if (!this.flash) return false;
        if (now - this.flash.startedAt < this.flash.durationMs) {
            return true;
        }
        this.flash = null;
        return false;
    }

    computeScreenRect(paginator, startChar, endChar, pageSlots, canvasEl) {
        if (!paginator || !canvasEl || !Array.isArray(pageSlots)) return null;
        const canvasRect = canvasEl.getBoundingClientRect();
        let minX = Infinity;
        let minY = Infinity;
        let maxX = -Infinity;
        let maxY = -Infinity;

        for (const slot of pageSlots) {
            if (!slot || slot.pageIdx < 0) continue;
            const rects = paginator.getRangeRectsOnPage(slot.pageIdx, startChar, endChar);
            for (const r of rects) {
                const lx = slot.x + r.x;
                const ty = slot.y + r.y;
                const rx = lx + r.w;
                const by = ty + r.h;
                if (lx < minX) minX = lx;
                if (ty < minY) minY = ty;
                if (rx > maxX) maxX = rx;
                if (by > maxY) maxY = by;
            }
        }

        if (!Number.isFinite(minX)) {
            return {
                left: canvasRect.left + canvasRect.width * 0.5,
                top: canvasRect.top + canvasRect.height * 0.4,
                right: canvasRect.left + canvasRect.width * 0.5,
                bottom: canvasRect.top + canvasRect.height * 0.45,
                width: 0,
                height: 24,
            };
        }

        return {
            left: canvasRect.left + minX,
            top: canvasRect.top + minY,
            right: canvasRect.left + maxX,
            bottom: canvasRect.top + maxY,
            width: maxX - minX,
            height: maxY - minY,
        };
    }

    _drawTouchHandle(ctx, geom, theme) {
        const accent = theme.accentBright || '#c8a258';
        const border = theme.isDark ? '#1e1813' : '#fffdf7';
        ctx.save();
        ctx.strokeStyle = accent;
        ctx.lineWidth = 2;
        ctx.beginPath();
        ctx.moveTo(geom.sx, geom.yTop);
        ctx.lineTo(geom.sx, geom.yBot);
        ctx.stroke();

        // Teardrop / knob handle attached to the tip of the stem
        const tipY = geom.up ? geom.yTop : geom.yBot;
        ctx.fillStyle = accent;
        ctx.strokeStyle = border;
        ctx.lineWidth = 1.4;
        ctx.beginPath();
        ctx.arc(geom.hx, geom.hy, 7.5, 0, Math.PI * 2);
        ctx.fill();
        ctx.stroke();

        ctx.strokeStyle = accent;
        ctx.lineWidth = 2.4;
        ctx.beginPath();
        ctx.moveTo(geom.sx, tipY);
        ctx.lineTo(geom.hx, geom.hy);
        ctx.stroke();
        ctx.restore();
    }

    drawPageOverlays(ctx, paginator, pageIdx, originX, originY, theme, now = performance.now(), options = {}) {
        if (!paginator || pageIdx < 0) return;

        // Flash highlight on jump to quote/tag_anchor/bookmark
        if (this.flash) {
            const elapsed = now - this.flash.startedAt;
            if (elapsed >= this.flash.durationMs) {
                this.flash = null;
            } else {
                const rects = paginator.getRangeRectsOnPage(pageIdx, this.flash.startChar, this.flash.endChar);
                if (rects.length > 0) {
                    const t = elapsed / this.flash.durationMs;
                    const pulse = 0.68 + 0.32 * Math.sin(t * Math.PI * 5);
                    const fade = Math.max(0, 1 - Math.pow(t, 1.4));
                    const alpha = fade * pulse;
                    ctx.save();
                    ctx.fillStyle = `rgba(242, 194, 68, ${(0.42 * alpha).toFixed(3)})`;
                    ctx.strokeStyle = `rgba(224, 162, 42, ${(0.92 * alpha).toFixed(3)})`;
                    ctx.lineWidth = 1.5;
                    for (const r of rects) {
                        const rx = originX + r.x - 2;
                        const ry = originY + r.y;
                        const rw = r.w + 4;
                        const rh = r.size + 4;
                        ctx.fillRect(rx, ry, rw, rh);
                        ctx.strokeRect(rx, ry, rw, rh);
                    }
                    ctx.restore();
                }
            }
        }

        // Active text selection
        if (this.selection && this.selection.endChar > this.selection.startChar) {
            const rects = paginator.getRangeRectsOnPage(pageIdx, this.selection.startChar, this.selection.endChar);
            if (rects.length > 0) {
                ctx.save();
                ctx.fillStyle = theme.isDark ? 'rgba(226, 174, 78, 0.34)' : 'rgba(210, 152, 46, 0.28)';
                for (const r of rects) {
                    ctx.fillRect(originX + r.x, originY + r.y + 1, r.w, r.size + 3);
                }
                const first = rects[0];
                const last = rects[rects.length - 1];
                if (this.selection.touchHandles) {
                    const page = paginator.getPage(pageIdx);
                    const vh = options.viewportHeight || 800;
                    const hasStart = !page || (this.selection.startChar >= page.startChar && this.selection.startChar < page.endChar) || pageIdx === 0;
                    const hasEnd = !page || (this.selection.endChar > page.startChar && this.selection.endChar <= page.endChar);
                    if (hasStart) {
                        this._drawTouchHandle(ctx, this._buildHandlePoint(originX, originY, first, 'start', vh), theme);
                    }
                    if (hasEnd) {
                        this._drawTouchHandle(ctx, this._buildHandlePoint(originX, originY, last, 'end', vh), theme);
                    }
                } else {
                    ctx.strokeStyle = theme.accentBright || '#c8a258';
                    ctx.lineWidth = 1.8;
                    ctx.beginPath();
                    ctx.moveTo(originX + first.x, originY + first.y);
                    ctx.lineTo(originX + first.x, originY + first.y + first.size + 4);
                    ctx.moveTo(originX + last.x + last.w, originY + last.y);
                    ctx.lineTo(originX + last.x + last.w, originY + last.y + last.size + 4);
                    ctx.stroke();
                }
                ctx.restore();
            }
        }
    }
}
