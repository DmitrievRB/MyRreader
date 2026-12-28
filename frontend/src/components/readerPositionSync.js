export const REMOTE_POSITION_PROMPT = 'Перейти к позиции с другого устройства?';

/**
 * Evaluates an incoming `book:position-updated` event against the active reader session.
 * Never performs a silent jump when the user has already started navigating or jumped explicitly.
 */
export function resolveRemotePositionUpdate({
    event,
    activeBookId,
    currentPos,
    userHasNavigated = false,
    openedWithExplicitJump = false,
    chapterCount = 0,
} = {}) {
    if (!event || !activeBookId || Number(event.bookId) !== Number(activeBookId)) {
        return { action: 'ignore', autoJump: false, target: null };
    }

    const rawChapter = Number(event.chapterIdx || 0);
    const chapterIdx = chapterCount > 0 ? Math.max(0, Math.min(chapterCount - 1, rawChapter)) : Math.max(0, rawChapter);
    const charOffset = Math.max(0, Number(event.charOffset || 0));
    const progressPercent = Math.max(0, Math.min(100, Number(event.progressPercent || 0)));
    const textAnchor = String(event.textAnchor || '');

    if (currentPos) {
        const sameChapter = Number(currentPos.chapterIdx || 0) === chapterIdx;
        const closeOffset = Math.abs(Number(currentPos.charOffset || 0) - charOffset) < 20;
        const closePercent = Math.abs(Number(currentPos.progressPercent || 0) - progressPercent) < 0.2;
        if (sameChapter && closeOffset && closePercent) {
            return { action: 'ignore', autoJump: false, target: null };
        }
    }

    // Never jump silently (especially if userHasNavigated or openedWithExplicitJump is true);
    // always ask via the toast action instead.
    void userHasNavigated;
    void openedWithExplicitJump;

    return {
        action: 'prompt',
        autoJump: false,
        message: REMOTE_POSITION_PROMPT,
        target: {
            chapterIdx,
            charOffset,
            textAnchor,
            progressPercent,
        },
    };
}
