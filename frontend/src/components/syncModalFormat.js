export function matchLabel(kind) {
    switch (kind) {
        case 'drive_id':
            return 'Связан';
        case 'md5':
            return 'Совпал по MD5';
        case 'filename':
            return 'Совпал по имени';
        case 'filename_conflict':
            return 'Конфликт MD5';
        case 'local_only':
            return 'Только локально';
        case 'remote_only':
            return 'Только в облаке';
        default:
            return kind;
    }
}

export function formatBytes(bytes) {
    if (!bytes || bytes <= 0) return '0 Б';
    if (bytes < 1024) return `${bytes} Б`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} КБ`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} МБ`;
}

export function formatTime(ms) {
    try {
        return new Date(ms).toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' });
    } catch (_) {
        return '';
    }
}

export function formatDateTime(ms) {
    try {
        return new Date(ms).toLocaleString('ru-RU', {
            day: '2-digit',
            month: '2-digit',
            hour: '2-digit',
            minute: '2-digit',
        });
    } catch (_) {
        return '';
    }
}

export function truncateMiddle(str, maxLen) {
    if (!str || str.length <= maxLen) return str || '';
    const head = Math.ceil((maxLen - 3) / 2);
    const tail = Math.floor((maxLen - 3) / 2);
    return `${str.slice(0, head)}...${str.slice(str.length - tail)}`;
}

export function escapeHtml(str) {
    return String(str || '')
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;');
}

export function escapeAttr(str) {
    return escapeHtml(str).replace(/'/g, '&#39;');
}

export function tryAutoPopulateFromJSON(raw) {
    const trimmed = (raw || '').trim();
    if (!trimmed.startsWith('{')) return null;
    try {
        const parsed = JSON.parse(trimmed);
        const src = parsed.installed || parsed;
        if (src && typeof src.client_id === 'string' && src.client_id.trim()) {
            return {
                clientId: src.client_id.trim(),
                clientSecret: typeof src.client_secret === 'string' ? src.client_secret.trim() : '',
            };
        }
    } catch (_) {
        // ignore
    }
    return null;
}
