export const DEFAULT_PROFILE_COLOR = '#C88A3B';
export const MAX_PROFILE_NAME_LEN = 40;

export const PROFILE_COLOR_PALETTE = [
    { hex: '#C88A3B', label: 'Янтарь' },
    { hex: '#9E4B3B', label: 'Бордо' },
    { hex: '#4F7B63', label: 'Изумруд' },
    { hex: '#4B6B8C', label: 'Сапфир' },
    { hex: '#7D5B8C', label: 'Слива' },
    { hex: '#B86B43', label: 'Терракота' },
    { hex: '#6B7852', label: 'Олива' },
    { hex: '#8A6F52', label: 'Орех' },
];

export function normalizeProfileColor(color, fallback = DEFAULT_PROFILE_COLOR) {
    const str = String(color ?? '');
    if (/[\u0000-\u001f]/.test(str)) {
        return fallback;
    }
    const raw = str.trim();
    if (!raw) {
        return fallback;
    }
    if (/^#[0-9a-fA-F]{6}$/.test(raw)) {
        return raw.toUpperCase();
    }
    if (/^#[0-9a-fA-F]{3}$/.test(raw)) {
        const [, r, g, b] = raw;
        return `#${r}${r}${g}${g}${b}${b}`.toUpperCase();
    }
    return fallback;
}

export function getProfileDisplayColor(profile) {
    return normalizeProfileColor(profile?.color, DEFAULT_PROFILE_COLOR);
}

export function getActiveProfileDisplay(profiles = [], activeProfile = null) {
    const list = Array.isArray(profiles) ? profiles : [];
    const found =
        (activeProfile && activeProfile.id
            ? list.find((p) => p && p.id === activeProfile.id) || activeProfile
            : null) ||
        list[0] ||
        null;
    if (!found) {
        return {
            id: 'default',
            name: 'Основной',
            color: DEFAULT_PROFILE_COLOR,
        };
    }
    return {
        id: String(found.id || 'default'),
        name: String(found.name || '').trim() || 'Основной',
        color: getProfileDisplayColor(found),
    };
}

export function validateProfileName(name, existingProfiles = [], excludeId = '') {
    const raw = String(name ?? '');
    if (/[\u0000-\u001f]/.test(raw)) {
        return { valid: false, error: 'Недопустимые символы в имени профиля', value: raw.trim() };
    }
    const trimmed = raw.trim();
    if (!trimmed) {
        return { valid: false, error: 'Введите имя профиля', value: '' };
    }
    if ([...trimmed].length > MAX_PROFILE_NAME_LEN) {
        return {
            valid: false,
            error: `Имя профиля слишком длинное (макс. ${MAX_PROFILE_NAME_LEN} символов)`,
            value: trimmed,
        };
    }
    const lower = trimmed.toLowerCase();
    const duplicate = (existingProfiles || []).some(
        (p) => p && p.id !== excludeId && String(p.name || '').trim().toLowerCase() === lower
    );
    if (duplicate) {
        return { valid: false, error: 'Профиль с таким именем уже существует', value: trimmed };
    }
    return { valid: true, error: '', value: trimmed };
}

export function canDeleteProfile(profile, allProfiles = [], activeProfileId = '') {
    if (!profile || !profile.id) {
        return { allowed: false, reason: 'Профиль не найден' };
    }
    if (!Array.isArray(allProfiles) || allProfiles.length <= 1) {
        return { allowed: false, reason: 'Нельзя удалить единственный профиль' };
    }
    if (profile.id === activeProfileId) {
        return { allowed: false, reason: 'Нельзя удалить активный профиль' };
    }
    return { allowed: true, reason: '' };
}

export function getShareTargetProfiles(allProfiles = [], activeProfileId = '') {
    if (!Array.isArray(allProfiles)) return [];
    return allProfiles.filter((p) => p && p.id && p.id !== activeProfileId);
}

export function formatShareBookOutcome(result, targetProfileName = '') {
    const rawTitle = String(result?.book?.title || '').trim();
    const title = rawTitle ? `«${rawTitle}»` : 'Книга';
    const cleanTarget = String(targetProfileName || '').trim();
    if (result?.alreadyExists) {
        const where = cleanTarget ? `в профиле «${cleanTarget}»` : 'в выбранном профиле';
        return { text: `${title} уже есть ${where}`, alreadyExists: true };
    }
    const where = cleanTarget ? `в профиль «${cleanTarget}»` : 'в выбранный профиль';
    return { text: `${title} скопирована ${where}`, alreadyExists: false };
}

export function mapProfileError(err) {
    const msg = String(err?.message || err || '').trim();
    const lower = msg.toLowerCase();
    if (lower.includes('cannot delete the last profile')) {
        return 'Нельзя удалить единственный профиль';
    }
    if (lower.includes('cannot delete the active profile')) {
        return 'Нельзя удалить активный профиль';
    }
    if (lower.includes('profile name cannot be empty')) {
        return 'Имя профиля не может быть пустым';
    }
    if (lower.includes('profile not found')) {
        return 'Профиль не найден';
    }
    if (lower.includes('invalid profile id')) {
        return 'Некорректный идентификатор профиля';
    }
    if (lower.includes('invalid color')) {
        return 'Некорректный цвет профиля';
    }
    return msg || 'Неизвестная ошибка профиля';
}

export function pickNextProfileColor(existingProfiles = []) {
    const used = new Set(
        (existingProfiles || []).map((p) => normalizeProfileColor(p?.color, '')).filter(Boolean)
    );
    const unused = PROFILE_COLOR_PALETTE.find((c) => !used.has(c.hex));
    return unused ? unused.hex : DEFAULT_PROFILE_COLOR;
}
