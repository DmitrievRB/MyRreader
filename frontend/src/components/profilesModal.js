import { api } from '../api.js';
import { state } from '../state.js';
import { escapeHtml, escapeAttr } from './libraryUtils.js';
import {
    PROFILE_COLOR_PALETTE,
    MAX_PROFILE_NAME_LEN,
    normalizeProfileColor,
    getProfileDisplayColor,
    getActiveProfileDisplay,
    validateProfileName,
    canDeleteProfile,
    mapProfileError,
    pickNextProfileColor,
} from './profileLogic.js';

const MODAL_ID = 'profiles-modal-backdrop';

let modalContext = {
    open: false,
    busy: false,
    editingId: '',
    editValue: '',
    confirmDeleteId: '',
    createName: '',
    createColor: '',
    errorText: '',
    showToast: null,
};

let profilesUpdatedListener = null;

function notifyToast(msg, isError = false) {
    if (typeof modalContext.showToast === 'function') {
        modalContext.showToast(msg, isError);
    }
}

async function syncProfilesState() {
    const [list, active] = await Promise.all([
        api.getProfiles(),
        api.getActiveProfile().catch(() => null),
    ]);
    state.profiles = Array.isArray(list) ? list : [];
    state.activeProfile = active || state.profiles[0] || null;
    window.dispatchEvent(new CustomEvent('myrreader:profiles-updated'));
}

export async function openProfilesModal({ showToast } = {}) {
    closeProfilesModal();

    modalContext = {
        open: true,
        busy: false,
        editingId: '',
        editValue: '',
        confirmDeleteId: '',
        createName: '',
        createColor: pickNextProfileColor(state.profiles),
        errorText: '',
        showToast: showToast || null,
    };

    try {
        await syncProfilesState();
        modalContext.createColor = pickNextProfileColor(state.profiles);
    } catch (err) {
        modalContext.errorText = mapProfileError(err);
    }

    profilesUpdatedListener = () => {
        if (modalContext.open) {
            renderProfilesModal();
        }
    };
    window.addEventListener('myrreader:profiles-updated', profilesUpdatedListener);

    renderProfilesModal();
}

export function closeProfilesModal() {
    modalContext.open = false;
    if (profilesUpdatedListener) {
        window.removeEventListener('myrreader:profiles-updated', profilesUpdatedListener);
        profilesUpdatedListener = null;
    }
    const existing = document.getElementById(MODAL_ID);
    if (existing) {
        existing.remove();
    }
}

function getOrCreateBackdrop() {
    let backdrop = document.getElementById(MODAL_ID);
    if (!backdrop) {
        backdrop = document.createElement('div');
        backdrop.id = MODAL_ID;
        backdrop.className = 'book-modal-backdrop';
        backdrop.addEventListener('click', (e) => {
            if (e.target === backdrop && !modalContext.busy) {
                closeProfilesModal();
            }
        });
        document.body.appendChild(backdrop);
    }
    return backdrop;
}

function renderProfilesModal() {
    if (!modalContext.open) return;
    const backdrop = getOrCreateBackdrop();
    const profiles = Array.isArray(state.profiles) ? state.profiles : [];
    const active = getActiveProfileDisplay(profiles, state.activeProfile);
    const selectedColor = normalizeProfileColor(modalContext.createColor, PROFILE_COLOR_PALETTE[0].hex);

    const rowsHtml = profiles
        .map((prof) => {
            const isActive = prof.id === active.id;
            const dotColor = getProfileDisplayColor(prof);
            const delCheck = canDeleteProfile(prof, profiles, active.id);
            const isEditing = modalContext.editingId === prof.id;
            const isConfirmingDelete = modalContext.confirmDeleteId === prof.id;

            if (isEditing) {
                return `
                    <form class="profile-row profile-row--editing" data-rename-form="${escapeAttr(prof.id)}">
                        <span class="profile-row__dot" style="background: ${escapeAttr(dotColor)};"></span>
                        <input
                            type="text"
                            class="book-modal__input profile-row__rename-input"
                            maxlength="${MAX_PROFILE_NAME_LEN}"
                            value="${escapeAttr(modalContext.editValue)}"
                            placeholder="Имя профиля"
                            ${modalContext.busy ? 'disabled' : ''}
                            required
                        />
                        <div class="profile-row__actions">
                            <button type="submit" class="btn btn--small btn--primary" ${modalContext.busy ? 'disabled' : ''}>Сохранить</button>
                            <button type="button" class="btn btn--small" data-cancel-rename ${modalContext.busy ? 'disabled' : ''}>Отмена</button>
                        </div>
                    </form>
                `;
            }

            if (isConfirmingDelete) {
                return `
                    <div class="profile-row profile-row--confirm-delete">
                        <div class="profile-row__confirm-text">
                            Удалить профиль <strong>«${escapeHtml(prof.name)}»</strong> и все его книги/настройки?
                        </div>
                        <div class="profile-row__actions">
                            <button
                                type="button"
                                class="btn btn--small btn--danger-outline"
                                data-confirm-delete-id="${escapeAttr(prof.id)}"
                                ${modalContext.busy ? 'disabled' : ''}
                            >Удалить навсегда</button>
                            <button
                                type="button"
                                class="btn btn--small"
                                data-cancel-delete
                                ${modalContext.busy ? 'disabled' : ''}
                            >Отмена</button>
                        </div>
                    </div>
                `;
            }

            return `
                <div class="profile-row ${isActive ? 'profile-row--active' : ''}">
                    <div class="profile-row__info">
                        <span class="profile-row__dot" style="background: ${escapeAttr(dotColor)};"></span>
                        <div class="profile-row__labels">
                            <div class="profile-row__name-line">
                                <span class="profile-row__name">${escapeHtml(prof.name)}</span>
                                ${isActive ? '<span class="profile-row__badge">Активный</span>' : ''}
                            </div>
                            <div class="profile-row__id">id: ${escapeHtml(prof.id)}</div>
                        </div>
                    </div>
                    <div class="profile-row__actions">
                        ${
                            !isActive
                                ? `<button type="button" class="btn btn--small btn--primary" data-switch-id="${escapeAttr(prof.id)}" ${modalContext.busy ? 'disabled' : ''}>Переключиться</button>`
                                : ''
                        }
                        <button
                            type="button"
                            class="btn btn--small"
                            data-start-rename-id="${escapeAttr(prof.id)}"
                            title="Переименовать профиль"
                            ${modalContext.busy ? 'disabled' : ''}
                        >✎</button>
                        <button
                            type="button"
                            class="btn btn--small btn--danger-outline"
                            data-ask-delete-id="${escapeAttr(prof.id)}"
                            title="${escapeAttr(delCheck.allowed ? 'Удалить профиль' : delCheck.reason)}"
                            ${!delCheck.allowed || modalContext.busy ? 'disabled' : ''}
                        >Удалить</button>
                    </div>
                </div>
            `;
        })
        .join('');

    const swatchesHtml = PROFILE_COLOR_PALETTE.map((c) => {
        const activeSwatch = c.hex === selectedColor;
        return `
            <button
                type="button"
                class="profile-swatch ${activeSwatch ? 'profile-swatch--active' : ''}"
                data-pick-color="${escapeAttr(c.hex)}"
                title="${escapeAttr(c.label)}"
                style="background: ${escapeAttr(c.hex)};"
                ${modalContext.busy ? 'disabled' : ''}
            ></button>
        `;
    }).join('');

    const errorHtml = modalContext.errorText
        ? `<div class="profiles-modal__error" role="alert">${escapeHtml(modalContext.errorText)}</div>`
        : '';

    backdrop.innerHTML = `
        <div class="book-modal profiles-modal" role="dialog" aria-modal="true" aria-labelledby="profiles-modal-title">
            <div class="book-modal__header">
                <h3 id="profiles-modal-title">Профили библиотеки</h3>
                <button type="button" id="profiles-modal-close" class="icon-btn" title="Закрыть" ${modalContext.busy ? 'disabled' : ''}>✕</button>
            </div>
            <div class="profiles-modal__body">
                <p class="profiles-modal__hint">
                    У каждого профиля — своя библиотека, позиции чтения, цитаты и облако. Шрифты и языковые слои общие.
                    При переключении приложение аккуратно перезапустится в выбранный профиль.
                </p>
                ${errorHtml}
                <div class="profiles-list" id="profiles-list">
                    ${rowsHtml || '<div class="profiles-modal__empty">Профили не найдены</div>'}
                </div>
                <form class="profiles-create-card" id="profile-create-form">
                    <div class="profiles-create-card__title">Новый профиль</div>
                    <div class="profiles-create-card__row">
                        <input
                            type="text"
                            id="profile-create-name"
                            class="book-modal__input"
                            placeholder="Имя, например: Мама, Сын…"
                            maxlength="${MAX_PROFILE_NAME_LEN}"
                            value="${escapeAttr(modalContext.createName)}"
                            ${modalContext.busy ? 'disabled' : ''}
                        />
                        <button type="submit" id="profile-create-submit" class="btn btn--primary btn--small" ${modalContext.busy ? 'disabled' : ''}>
                            + Создать
                        </button>
                    </div>
                    <div class="profile-color-row">
                        <span class="profile-color-row__label">Цвет:</span>
                        <div class="profile-color-swatches">${swatchesHtml}</div>
                        <input
                            type="color"
                            id="profile-create-color-custom"
                            class="profile-color-custom"
                            value="${escapeAttr(selectedColor)}"
                            title="Свой цвет"
                            ${modalContext.busy ? 'disabled' : ''}
                        />
                    </div>
                </form>
            </div>
        </div>
    `;

    wireModalEvents(backdrop, profiles, active);
}

function wireModalEvents(backdrop, profiles, active) {
    backdrop.querySelector('#profiles-modal-close')?.addEventListener('click', () => {
        if (!modalContext.busy) closeProfilesModal();
    });

    backdrop.querySelectorAll('[data-switch-id]').forEach((btn) => {
        btn.addEventListener('click', async () => {
            const targetId = btn.dataset.switchId;
            if (!targetId || targetId === active.id || modalContext.busy) return;
            modalContext.busy = true;
            modalContext.errorText = '';
            renderProfilesModal();
            notifyToast('Переключение профиля…');
            try {
                await api.switchProfile(targetId);
            } catch (err) {
                modalContext.busy = false;
                modalContext.errorText = mapProfileError(err);
                notifyToast(`Не удалось переключить профиль: ${modalContext.errorText}`, true);
                renderProfilesModal();
            }
        });
    });

    backdrop.querySelectorAll('[data-start-rename-id]').forEach((btn) => {
        btn.addEventListener('click', () => {
            const id = btn.dataset.startRenameId;
            const target = profiles.find((p) => p.id === id);
            if (!target) return;
            modalContext.editingId = id;
            modalContext.editValue = target.name || '';
            modalContext.confirmDeleteId = '';
            modalContext.errorText = '';
            renderProfilesModal();
            const input = backdrop.querySelector('.profile-row__rename-input');
            input?.focus();
            input?.select();
        });
    });

    backdrop.querySelector('[data-cancel-rename]')?.addEventListener('click', () => {
        modalContext.editingId = '';
        modalContext.editValue = '';
        modalContext.errorText = '';
        renderProfilesModal();
    });

    backdrop.querySelector('[data-rename-form]')?.addEventListener('submit', async (e) => {
        e.preventDefault();
        if (modalContext.busy) return;
        const form = e.currentTarget;
        const id = form.dataset.renameForm;
        const input = form.querySelector('.profile-row__rename-input');
        const raw = input ? input.value : '';
        modalContext.editValue = raw;
        const check = validateProfileName(raw, profiles, id);
        if (!check.valid) {
            modalContext.errorText = check.error;
            renderProfilesModal();
            backdrop.querySelector('.profile-row__rename-input')?.focus();
            return;
        }
        modalContext.busy = true;
        modalContext.errorText = '';
        renderProfilesModal();
        try {
            await api.renameProfile(id, check.value);
            await syncProfilesState();
            modalContext.busy = false;
            modalContext.editingId = '';
            modalContext.editValue = '';
            notifyToast(`Профиль переименован в «${check.value}»`);
            renderProfilesModal();
        } catch (err) {
            modalContext.busy = false;
            modalContext.errorText = mapProfileError(err);
            renderProfilesModal();
        }
    });

    backdrop.querySelectorAll('[data-ask-delete-id]').forEach((btn) => {
        btn.addEventListener('click', () => {
            const id = btn.dataset.askDeleteId;
            const target = profiles.find((p) => p.id === id);
            const check = canDeleteProfile(target, profiles, active.id);
            if (!check.allowed) {
                modalContext.errorText = check.reason;
                renderProfilesModal();
                return;
            }
            modalContext.confirmDeleteId = id;
            modalContext.editingId = '';
            modalContext.errorText = '';
            renderProfilesModal();
        });
    });

    backdrop.querySelector('[data-cancel-delete]')?.addEventListener('click', () => {
        modalContext.confirmDeleteId = '';
        modalContext.errorText = '';
        renderProfilesModal();
    });

    backdrop.querySelector('[data-confirm-delete-id]')?.addEventListener('click', async (e) => {
        const id = e.currentTarget.dataset.confirmDeleteId;
        if (!id || modalContext.busy) return;
        const target = profiles.find((p) => p.id === id);
        const check = canDeleteProfile(target, profiles, active.id);
        if (!check.allowed) {
            modalContext.errorText = check.reason;
            modalContext.confirmDeleteId = '';
            renderProfilesModal();
            return;
        }
        modalContext.busy = true;
        modalContext.errorText = '';
        renderProfilesModal();
        try {
            await api.deleteProfile(id);
            await syncProfilesState();
            modalContext.busy = false;
            modalContext.confirmDeleteId = '';
            modalContext.createColor = pickNextProfileColor(state.profiles);
            notifyToast(`Профиль «${target?.name || id}» удалён`);
            renderProfilesModal();
        } catch (err) {
            modalContext.busy = false;
            modalContext.errorText = mapProfileError(err);
            renderProfilesModal();
        }
    });

    const nameInput = backdrop.querySelector('#profile-create-name');
    nameInput?.addEventListener('input', (e) => {
        modalContext.createName = e.target.value;
    });

    backdrop.querySelectorAll('[data-pick-color]').forEach((btn) => {
        btn.addEventListener('click', () => {
            modalContext.createColor = normalizeProfileColor(btn.dataset.pickColor);
            renderProfilesModal();
        });
    });

    backdrop.querySelector('#profile-create-color-custom')?.addEventListener('input', (e) => {
        modalContext.createColor = normalizeProfileColor(e.target.value);
        backdrop.querySelectorAll('[data-pick-color]').forEach((b) => {
            b.classList.toggle('profile-swatch--active', b.dataset.pickColor === modalContext.createColor);
        });
    });

    backdrop.querySelector('#profile-create-form')?.addEventListener('submit', async (e) => {
        e.preventDefault();
        if (modalContext.busy) return;
        const raw = nameInput ? nameInput.value : modalContext.createName;
        modalContext.createName = raw;
        const check = validateProfileName(raw, profiles);
        if (!check.valid) {
            modalContext.errorText = check.error;
            renderProfilesModal();
            backdrop.querySelector('#profile-create-name')?.focus();
            return;
        }
        modalContext.busy = true;
        modalContext.errorText = '';
        renderProfilesModal();
        try {
            const color = normalizeProfileColor(modalContext.createColor);
            const created = await api.createProfile(check.value, color);
            await syncProfilesState();
            modalContext.busy = false;
            modalContext.createName = '';
            modalContext.createColor = pickNextProfileColor(state.profiles);
            notifyToast(`Профиль «${created?.name || check.value}» создан`);
            renderProfilesModal();
        } catch (err) {
            modalContext.busy = false;
            modalContext.errorText = mapProfileError(err);
            renderProfilesModal();
        }
    });
}
