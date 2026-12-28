export function describeReflectionButton(btnState, isRunning = false, progressEvent = null) {
    if (isRunning) {
        const pct = Number(progressEvent?.progress || 0);
        return {
            mode: 'running',
            label: 'Осмысляю…',
            badgeText: pct > 0 ? `${pct}%` : '…',
            title: progressEvent?.message || 'Идёт анализ картотеки…',
            stateLabel: 'В процессе',
        };
    }

    const total = Number(btnState?.totalQuotes || 0);
    const newCnt = Number(btnState?.newQuotesCount || 0);
    const isCalling = btnState?.state === 'calling' && total > 0;

    if (isCalling) {
        return {
            mode: 'calling',
            label: 'Осмыслить',
            badgeText: newCnt > 0 ? `+${newCnt}` : '✨',
            title: btnState?.hint || 'Пора осмыслить накопленные записи (≥ 7 дней)',
            stateLabel: 'Зовёт',
        };
    }

    return {
        mode: 'sleeping',
        label: 'Осмыслить',
        badgeText: newCnt > 0 ? `+${newCnt}` : '🌙',
        title: btnState?.hint || 'Спит (< 7 дней) · можно запустить вручную в любой момент',
        stateLabel: 'Спит',
    };
}

export function formatMatrixRowVisuals(row) {
    const emptySet = new Set(row?.emptyRoles || []);
    const lowData = Boolean(row?.lowData);

    const cellClass = (roleKey) => {
        if (lowData) return 'cf-matrix-cell cf-matrix-cell--muted';
        const cnt =
            roleKey === 'yellow'
                ? Number(row?.yellowCount || 0)
                : roleKey === 'green'
                  ? Number(row?.greenCount || 0)
                  : Number(row?.redCount || 0);
        if (cnt === 0 && emptySet.has(roleKey)) {
            if (roleKey === 'red') return 'cf-matrix-cell cf-matrix-cell--empty-red';
            return 'cf-matrix-cell cf-matrix-cell--empty-warn';
        }
        return 'cf-matrix-cell';
    };

    let statusBadgeText = 'Сбалансировано';
    let statusBadgeCls = 'cf-matrix-badge--ok';
    if (lowData) {
        statusBadgeText = row?.lowDataNotice || 'Пока мало данных для устойчивых выводов';
        statusBadgeCls = 'cf-matrix-badge--low';
    } else if (row?.hasSkew) {
        statusBadgeText = row?.alertMessage || 'Перекос по ролям';
        statusBadgeCls = 'cf-matrix-badge--warn';
    }

    return {
        lowData,
        cellClass,
        statusBadgeText,
        statusBadgeCls,
        hasEmptyRed: !lowData && emptySet.has('red'),
    };
}

export function buildClusterNoteDraft(cluster, quotesById) {
    const lines = [];
    if (cluster?.insight) lines.push(cluster.insight);
    if (cluster?.representative) {
        lines.push('');
        lines.push(`Ключевая мысль: «${cluster.representative}»`);
    }
    const members = (cluster?.quoteIds || [])
        .map((id) => quotesById?.get(Number(id)))
        .filter(Boolean);
    if (members.length > 0) {
        lines.push('');
        lines.push('Связанные цитаты:');
        for (const q of members) {
            const roleIcon = q.role === 'green' ? '🟢' : q.role === 'red' ? '🔴' : '🟡';
            lines.push(`- ${roleIcon} «${q.text}»`);
            if (q.comment) lines.push(`  Комментарий: ${q.comment}`);
        }
    }
    const tags = Array.isArray(cluster?.tagNames) && cluster.tagNames.length > 0
        ? cluster.tagNames.slice()
        : (cluster?.keywords || []).slice(0, 3);
    return {
        title: cluster?.title || 'Вывод по кластеру',
        body: lines.join('\n').trim(),
        tags,
        status: 'repository',
    };
}

export function buildAxisNoteDraft(axis, quotesById) {
    const lines = [];
    if (axis?.description) lines.push(axis.description);
    if (Array.isArray(axis?.bucketLabels) && axis.bucketLabels.length > 0) {
        lines.push(`Связывает темы: ${axis.bucketLabels.join(' · ')}`);
    }
    const members = (axis?.quoteIds || [])
        .map((id) => quotesById?.get(Number(id)))
        .filter(Boolean);
    if (members.length > 0) {
        lines.push('');
        lines.push('Опорные цитаты:');
        for (const q of members) {
            const roleIcon = q.role === 'green' ? '🟢' : q.role === 'red' ? '🔴' : '🟡';
            const tagTxt = (q.tags || []).map((t) => `#${t.name}`).join(' ');
            lines.push(`- ${roleIcon} ${tagTxt ? `[${tagTxt}] ` : ''}«${q.text}»`);
        }
    }
    const tagNames = new Set();
    for (const q of members) {
        for (const t of q.tags || []) {
            if (t?.name) tagNames.add(t.name);
        }
    }
    return {
        title: `Сквозная ось: ${axis?.title || 'Общий мотив'}`,
        body: lines.join('\n').trim(),
        tags: Array.from(tagNames),
        status: 'repository',
    };
}
