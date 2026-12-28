<#
.SYNOPSIS
  Формирует компактный снимок состояния проекта docs/NOTEBOOK_SYNC.md без запуска тестов и сборки.

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File scripts\export-notebook-sync.ps1
  powershell -ExecutionPolicy Bypass -File scripts\export-notebook-sync.ps1 -RecentCommits 8 -MaxFiles 20
#>
param(
    [string]$OutputPath = '',
    [int]$RecentCommits = 5,
    [int]$MaxFiles = 15
)

$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8

$root = Split-Path -Parent $PSScriptRoot
if ([string]::IsNullOrWhiteSpace($OutputPath)) {
    $OutputPath = Join-Path $root 'docs\NOTEBOOK_SYNC.md'
} elseif (-not [System.IO.Path]::IsPathRooted($OutputPath)) {
    $OutputPath = Join-Path $root $OutputPath
}

$utf8NoBom = New-Object System.Text.UTF8Encoding($false)
$safeDir = ($root -replace '\\', '/')
$gitBase = @('-c', "safe.directory=$safeDir", '-c', 'core.quotepath=false')

function Read-Utf8Lines {
    param([string]$Path)
    if (-not (Test-Path -LiteralPath $Path)) {
        return @()
    }
    $text = [System.IO.File]::ReadAllText($Path, [System.Text.Encoding]::UTF8)
    return ($text -split "`r?`n")
}

function Invoke-Git {
    param([string[]]$GitArgs)
    $allArgs = $gitBase + $GitArgs
    $out = & git -C $root @allArgs 2>$null
    if ($LASTEXITCODE -ne 0) {
        return @()
    }
    return @($out)
}

function Get-SectionLines {
    param([string[]]$Lines, [string]$HeadingPrefix)
    $collecting = $false
    $result = New-Object System.Collections.Generic.List[string]
    foreach ($line in $Lines) {
        if ($line -match '^##\s+') {
            if ($collecting) {
                break
            }
            if ($line.StartsWith($HeadingPrefix)) {
                $collecting = $true
            }
            continue
        }
        if ($collecting) {
            $result.Add($line)
        }
    }
    return $result.ToArray()
}

function Trim-Text {
    param([string]$Text, [int]$MaxLen = 280)
    if ([string]::IsNullOrWhiteSpace($Text)) {
        return ''
    }
    $clean = $Text.Trim()
    if ($clean.Length -le $MaxLen) {
        return $clean
    }
    return ($clean.Substring(0, $MaxLen).TrimEnd(' ', ',', ';', '.') + '…')
}

function Extract-BulletValue {
    param([string[]]$Lines, [string]$Prefix)
    foreach ($line in $Lines) {
        $trimmed = $line.Trim()
        if ($trimmed.StartsWith($Prefix)) {
            return $trimmed.Substring($Prefix.Length).Trim()
        }
    }
    return ''
}

function Is-DataPathLine {
    param([string]$Line)
    $t = $Line.Trim()
    if ($t -match '^[MARCDU?!]{1,2}\s+("?)data/') {
        return $true
    }
    if ($t -match '^("?)data/') {
        return $true
    }
    return $false
}

# --- 1. Git-метаданные ---
$nowStr = Get-Date -Format 'yyyy-MM-dd HH:mm'
$branch = (Invoke-Git -GitArgs @('rev-parse', '--abbrev-ref', 'HEAD') | Select-Object -First 1)
if ([string]::IsNullOrWhiteSpace($branch)) { $branch = 'unknown' }
$shortHash = (Invoke-Git -GitArgs @('rev-parse', '--short', 'HEAD') | Select-Object -First 1)
if ([string]::IsNullOrWhiteSpace($shortHash)) { $shortHash = 'unknown' }
$lastCommitLine = (Invoke-Git -GitArgs @('log', '-1', '--format=%cs — %s') | Select-Object -First 1)

# --- 2. Чтение STATE.md, GEMINI.md, DECISIONS.md ---
$stateLines = Read-Utf8Lines -Path (Join-Path $root 'docs\STATE.md')
$geminiLines = Read-Utf8Lines -Path (Join-Path $root 'GEMINI.md')
$decisionsLines = Read-Utf8Lines -Path (Join-Path $root 'docs\DECISIONS.md')

$statusSummary = Extract-BulletValue -Lines $stateLines -Prefix '- **Ветка / Статус:**'
$lastCheck = Trim-Text -Text (Extract-BulletValue -Lines $stateLines -Prefix '- **Последняя проверка:**') -MaxLen 600

$stagesSection = Get-SectionLines -Lines $stateLines -HeadingPrefix '## Завершённые этапы'
$stageRows = @()
foreach ($line in $stagesSection) {
    $t = $line.Trim()
    if ($t.StartsWith('|') -and $t.EndsWith('|')) {
        $cols = $t.Trim('|').Split('|') | ForEach-Object { $_.Trim() }
        if ($cols.Count -ge 3) {
            if ($cols[0] -eq 'Этап' -or $cols[0] -match '^-+$') {
                continue
            }
            $stageRows += [pscustomobject]@{
                Stage   = $cols[0]
                Summary = $cols[1]
                Status  = $cols[2]
            }
        }
    }
}

$nextSection = Get-SectionLines -Lines $stateLines -HeadingPrefix '## Следующая задача в очереди'
$nextTask = Extract-BulletValue -Lines $nextSection -Prefix '- **Задача:**'
$focusFiles = Extract-BulletValue -Lines $nextSection -Prefix '- **Файлы в фокусе:**'
$acceptance = Extract-BulletValue -Lines $nextSection -Prefix '- **Критерий готовности:**'

$gotchasSection = Get-SectionLines -Lines $stateLines -HeadingPrefix '## Актуальные грабли / Окружение'
$allGotchas = @()
foreach ($line in $gotchasSection) {
    $t = $line.Trim()
    if ($t.StartsWith('- ')) {
        $allGotchas += $t
    }
}
$priorityGotchas = @($allGotchas | Where-Object { $_ -match 'На решение пользователя|открыт|внимание|исключ' })
$otherGotchas = @($allGotchas | Where-Object { $priorityGotchas -notcontains $_ })
$selectedGotchas = @($priorityGotchas + $otherGotchas | Select-Object -First 6)

$invariantsSection = Get-SectionLines -Lines $geminiLines -HeadingPrefix '## Инварианты и запреты (Табу)'
$invariants = @()
foreach ($line in $invariantsSection) {
    $t = $line.Trim()
    if ($t.StartsWith('- ')) {
        $invariants += $t
    }
}

$adrSection = Get-SectionLines -Lines $decisionsLines -HeadingPrefix '## Реестр решений'
$adrItems = @()
foreach ($line in $adrSection) {
    $t = $line.Trim()
    if ($t.StartsWith('|') -and $t.EndsWith('|')) {
        $cols = $t.Trim('|').Split('|') | ForEach-Object { $_.Trim() }
        if ($cols.Count -ge 4 -and $cols[0] -match '^ADR-\d+') {
            $adrItems += "- **$($cols[0])** ($($cols[1])): $($cols[3])"
        }
    }
}

# --- 3. Изменения git ---
$rawStatus = Invoke-Git -GitArgs @('status', '--short')
$filteredStatus = @($rawStatus | Where-Object { -not [string]::IsNullOrWhiteSpace($_) -and -not (Is-DataPathLine $_) })

$commitCountRaw = (Invoke-Git -GitArgs @('rev-list', '--count', 'HEAD') | Select-Object -First 1)
$commitCount = 0
[int]::TryParse($commitCountRaw, [ref]$commitCount) | Out-Null

$recentCount = [Math]::Max(1, $RecentCommits)
$recentLog = Invoke-Git -GitArgs @('log', '-n', "$recentCount", '--format=- `%h` (%cs) %s')

$diffStatFiltered = @()
if ($commitCount -gt 1) {
    $stepsBack = [Math]::Min($recentCount, $commitCount - 1)
    $rawDiffStat = Invoke-Git -GitArgs @('diff', '--stat=80', "HEAD~$stepsBack..HEAD")
    foreach ($line in $rawDiffStat) {
        $t = $line.Trim()
        if ([string]::IsNullOrWhiteSpace($t)) { continue }
        if ($t -match '^\d+\s+file[s]?\s+changed') { continue }
        if (Is-DataPathLine $t) { continue }
        $diffStatFiltered += $t
    }
}

# --- 4. Сборка Markdown ---
$sb = New-Object System.Text.StringBuilder
[void]$sb.AppendLine('# Notebook Sync — Источник (MyRreader)')
[void]$sb.AppendLine('')
[void]$sb.AppendLine("- **Обновлено:** $nowStr")
[void]$sb.AppendLine("- **Ветка:** ``$branch``")
[void]$sb.AppendLine("- **Последний коммит:** ``$shortHash``" + $(if ($lastCommitLine) { " ($lastCommitLine)" } else { '' }))
[void]$sb.AppendLine('')

[void]$sb.AppendLine('## 1. Краткий статус этапов и активный шаг')
if ($statusSummary) {
    [void]$sb.AppendLine("- **Статус:** $statusSummary")
}
if ($lastCheck) {
    [void]$sb.AppendLine("- **Последняя проверка:** $lastCheck")
}
if ($nextTask) {
    [void]$sb.AppendLine("- **Активный шаг:** $nextTask")
}

if ($stageRows.Count -gt 0) {
    $doneRows = @($stageRows | Where-Object { $_.Status -match '^Завершён|^Завершен' })
    $activeRows = @($stageRows | Where-Object { $_.Status -notmatch '^Завершён|^Завершен' })
    [void]$sb.AppendLine('')
    [void]$sb.AppendLine("| Этап | Кратко | Статус |")
    [void]$sb.AppendLine("|---|---|---|")
    if ($doneRows.Count -gt 5) {
        $collapsedCount = $doneRows.Count - 4
        [void]$sb.AppendLine("| Ранние ($collapsedCount) | См. подробную историю в ``docs/CHANGELOG_STAGES.md`` | Завершены |")
        $tailDone = @($doneRows | Select-Object -Last 4)
        foreach ($r in $tailDone) {
            [void]$sb.AppendLine("| $($r.Stage) | $($r.Summary) | $($r.Status) |")
        }
    } else {
        foreach ($r in $doneRows) {
            [void]$sb.AppendLine("| $($r.Stage) | $($r.Summary) | $($r.Status) |")
        }
    }
    foreach ($r in $activeRows) {
        [void]$sb.AppendLine("| $($r.Stage) | $($r.Summary) | $($r.Status) |")
    }
}
[void]$sb.AppendLine('')

[void]$sb.AppendLine('## 2. Изменённые файлы и последние коммиты')
[void]$sb.AppendLine('### Рабочее дерево (`git status --short`, без `data/`)')
if ($filteredStatus.Count -eq 0) {
    [void]$sb.AppendLine('Рабочее дерево чистое.')
} else {
    [void]$sb.AppendLine('```text')
    $shownStatus = @($filteredStatus | Select-Object -First $MaxFiles)
    foreach ($s in $shownStatus) {
        [void]$sb.AppendLine($s)
    }
    if ($filteredStatus.Count -gt $MaxFiles) {
        $extra = $filteredStatus.Count - $MaxFiles
        [void]$sb.AppendLine("... и ещё $extra")
    }
    [void]$sb.AppendLine('```')
}
[void]$sb.AppendLine('')

[void]$sb.AppendLine("### Последние $recentCount коммитов")
if ($recentLog.Count -eq 0) {
    [void]$sb.AppendLine('- Нет данных git log.')
} else {
    foreach ($c in $recentLog) {
        [void]$sb.AppendLine($c)
    }
}
[void]$sb.AppendLine('')

[void]$sb.AppendLine("### Топ-изменения за последние коммиты (без ``data/``)")
if ($diffStatFiltered.Count -eq 0) {
    [void]$sb.AppendLine('Нет изменений между коммитами.')
} else {
    [void]$sb.AppendLine('```text')
    $shownDiff = @($diffStatFiltered | Select-Object -First $MaxFiles)
    foreach ($d in $shownDiff) {
        [void]$sb.AppendLine($d)
    }
    if ($diffStatFiltered.Count -gt $MaxFiles) {
        $extra = $diffStatFiltered.Count - $MaxFiles
        [void]$sb.AppendLine("... и ещё $extra")
    }
    [void]$sb.AppendLine('```')
}
[void]$sb.AppendLine('')

[void]$sb.AppendLine('## 3. Файлы в фокусе и критичные инварианты')
if ($focusFiles) {
    [void]$sb.AppendLine("- **Файлы в фокусе:** $focusFiles")
} else {
    [void]$sb.AppendLine('- **Файлы в фокусе:** не указаны в `docs/STATE.md`.')
}
[void]$sb.AppendLine('')

[void]$sb.AppendLine('### Инварианты и запреты (из `GEMINI.md`)')
foreach ($inv in $invariants) {
    [void]$sb.AppendLine($inv)
}
[void]$sb.AppendLine('')

[void]$sb.AppendLine('### Реестр решений (из `docs/DECISIONS.md`)')
foreach ($adr in $adrItems) {
    [void]$sb.AppendLine($adr)
}
[void]$sb.AppendLine('')

[void]$sb.AppendLine('## 4. Следующий шаг / открытые вопросы')
if ($nextTask) {
    [void]$sb.AppendLine("- **Следующий шаг:** $nextTask")
}
if ($acceptance) {
    [void]$sb.AppendLine("- **Критерий готовности:** $acceptance")
}
if ($selectedGotchas.Count -gt 0) {
    [void]$sb.AppendLine('')
    [void]$sb.AppendLine('### Открытые вопросы и актуальные ограничения')
    foreach ($g in $selectedGotchas) {
        [void]$sb.AppendLine($g)
    }
}

$outDir = Split-Path -Parent $OutputPath
if (-not (Test-Path -LiteralPath $outDir)) {
    New-Item -ItemType Directory -Path $outDir -Force | Out-Null
}
[System.IO.File]::WriteAllText($OutputPath, $sb.ToString().TrimEnd() + "`n", $utf8NoBom)

$fi = Get-Item -LiteralPath $OutputPath
$kb = [math]::Round($fi.Length / 1024, 2)
Write-Host ("NOTEBOOK_SYNC: {0} ({1} байт, {2} КБ)" -f $fi.FullName, $fi.Length, $kb)
