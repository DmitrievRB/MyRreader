package reflection

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"

	"MyRreader/internal/models"
)

const (
	clusterMergeThreshold       = 0.19
	largeClusterMergeThreshold  = 0.25
	largeClusterSoftCap         = 7
	lowDataTagThreshold         = 3
	lowDataCollectionThreshold  = 5
	coOccurrenceMinCount        = 2
	coOccurrenceMinJaccard      = 0.25
	coOccurrenceMinOverlap      = 0.40
	typoCanonicalMinStemRunes   = 5
)

// ComputeButtonState calculates whether the "Осмыслить" button is sleeping (< 7 days)
// or calling (>= 7 days or unanalysed with existing quotes).
func ComputeButtonState(nowMs, lastRunID, lastRunAtMs int64, quotes []models.Quote) models.ReflectionButtonState {
	activeCount := 0
	newCount := 0
	for _, q := range quotes {
		if q.DeletedAt != 0 || q.Kind != models.QuoteKindQuote {
			continue
		}
		activeCount++
		if lastRunAtMs <= 0 || q.CreatedAt > lastRunAtMs || q.UpdatedAt > lastRunAtMs {
			newCount++
		}
	}

	out := models.ReflectionButtonState{
		State:          models.ReflectionStateSleeping,
		TotalQuotes:    activeCount,
		NewQuotesCount: newCount,
		LastRunID:      lastRunID,
		LastRunAtMs:    lastRunAtMs,
		ThresholdDays:  models.ReflectionThresholdDays,
	}

	if activeCount == 0 {
		out.Label = "Спит"
		out.Hint = "Добавьте цитаты в картотеку, чтобы запустить осмысление"
		return out
	}

	if lastRunAtMs <= 0 {
		out.State = models.ReflectionStateCalling
		out.Label = "Зовёт"
		out.Hint = fmt.Sprintf("Готово к первому осмыслению · записей: %d", activeCount)
		return out
	}

	elapsedMs := nowMs - lastRunAtMs
	if elapsedMs < 0 {
		elapsedMs = 0
	}
	out.DaysSinceRun = math.Round((float64(elapsedMs)/float64(24*60*60*1000))*10) / 10

	if elapsedMs >= models.ReflectionThresholdMs {
		out.State = models.ReflectionStateCalling
		out.Label = "Зовёт"
		if newCount > 0 {
			out.Hint = fmt.Sprintf("Прошло %.0f дн. · новых записей: %d", out.DaysSinceRun, newCount)
		} else {
			out.Hint = fmt.Sprintf("Прошло %.0f дн. — пора переосмыслить подборку", out.DaysSinceRun)
		}
		return out
	}

	out.State = models.ReflectionStateSleeping
	out.Label = "Спит"
	if newCount > 0 {
		out.Hint = fmt.Sprintf("Спит (%.1f из %d дн.) · новых записей: %d (можно запустить вручную)", out.DaysSinceRun, models.ReflectionThresholdDays, newCount)
	} else {
		out.Hint = fmt.Sprintf("Спит (%.1f из %d дн.) · можно запустить вручную в любой момент", out.DaysSinceRun, models.ReflectionThresholdDays)
	}
	return out
}

type docFeatures struct {
	quote          models.Quote
	tagSet         map[string]string // norm -> display
	stemCounts     map[string]float64
	trigramCounts  map[string]float64
	bigramStems    map[string]string // "stemA stemB" -> readable phrase
	vector         map[string]float64
	stemTFIDF      map[string]float64
}

// Analyze executes the autonomous pure-Go Layer 2 reflection pipeline over active quotes, tags, and meta-tags.
func Analyze(quotes []models.Quote, tags []models.QuoteTag, metaTags []models.MetaTag) models.ReflectionSummary {
	activeQuotes := make([]models.Quote, 0, len(quotes))
	for _, q := range quotes {
		if q.DeletedAt == 0 && q.Kind == models.QuoteKindQuote {
			activeQuotes = append(activeQuotes, q)
		}
	}

	activeTags := make([]models.QuoteTag, 0, len(tags))
	for _, t := range tags {
		if t.DeletedAt == 0 {
			activeTags = append(activeTags, t)
		}
	}

	matrixRows := buildSemanticMatrix(activeQuotes, activeTags, metaTags)

	if len(activeQuotes) == 0 {
		return models.ReflectionSummary{
			Overview:         "Пока нет цитат для анализа. Выделяйте фрагменты при чтении, чтобы запустить осмысление.",
			QuotesScanned:    0,
			TagsScanned:      len(activeTags),
			HasEnoughData:    false,
			LowDataNotice:    "Пока мало данных для устойчивых выводов",
			LLMStatus:        "disabled",
			Clusters:         []models.ReflectionClusterView{},
			Singletons:       []models.SingletonCandidate{},
			MetaTagProposals: []models.MetaTagProposal{},
			MatrixRows:       matrixRows,
			CrossCuttingAxes: []models.CrossCuttingAxis{},
		}
	}

	docs, stemLabels := buildDocFeatures(activeQuotes)
	clusters, singletons := clusterDocuments(docs, stemLabels, matrixRows)
	proposals := buildMetaTagProposals(activeQuotes, activeTags, metaTags)
	axes := detectCrossCuttingAxes(docs, clusters, stemLabels)

	hasEnough := len(activeQuotes) >= lowDataCollectionThreshold
	lowDataNotice := ""
	if !hasEnough {
		lowDataNotice = fmt.Sprintf("Пока мало данных для устойчивых выводов (проанализировано цитат: %d; желательно от %d)", len(activeQuotes), lowDataCollectionThreshold)
	}

	summary := models.ReflectionSummary{
		QuotesScanned:    len(activeQuotes),
		TagsScanned:      len(activeTags),
		HasEnoughData:    hasEnough,
		LowDataNotice:    lowDataNotice,
		LLMStatus:        "disabled",
		Clusters:         clusters,
		Singletons:       singletons,
		MetaTagProposals: proposals,
		MatrixRows:       matrixRows,
		CrossCuttingAxes: axes,
	}
	summary.Overview = buildOverviewText(summary)
	return summary
}

func buildDocFeatures(quotes []models.Quote) ([]docFeatures, map[string]string) {
	type rawDoc struct {
		q          models.Quote
		tagSet     map[string]string
		textWords  []string
		noteWords  []string
		rawStems   []string
	}

	rawDocs := make([]rawDoc, len(quotes))
	stemFreq := make(map[string]int)
	stemSurface := make(map[string]map[string]int)

	recordSurface := func(stem, surface string) {
		if stem == "" || surface == "" {
			return
		}
		m, ok := stemSurface[stem]
		if !ok {
			m = make(map[string]int)
			stemSurface[stem] = m
		}
		m[surface]++
	}

	for i, q := range quotes {
		tWords := TokenizeWords(q.Text)
		cWords := TokenizeWords(q.Comment)
		tagSet := make(map[string]string, len(q.Tags))
		for _, t := range q.Tags {
			norm := t.NormalizedName
			if norm == "" {
				norm = models.NormalizeTagName(t.Name)
			}
			if norm != "" {
				tagSet[norm] = t.Name
			}
		}
		stems := make([]string, 0, len(tWords)+len(cWords))
		for _, w := range tWords {
			st := StemWord(w)
			if st != "" {
				stemFreq[st]++
				recordSurface(st, w)
				stems = append(stems, st)
			}
		}
		for _, w := range cWords {
			st := StemWord(w)
			if st != "" {
				stemFreq[st]++
				recordSurface(st, w)
				stems = append(stems, st)
			}
		}
		rawDocs[i] = rawDoc{
			q:         q,
			tagSet:    tagSet,
			textWords: tWords,
			noteWords: cWords,
			rawStems:  stems,
		}
	}

	// Canonicalize typo variants (edit distance <= 1 for stems >= 5 runes with same leading rune)
	canonicalMap := buildTypoCanonicalMap(stemFreq)

	// Choose most representative readable surface word per canonical stem
	mergedSurface := make(map[string]map[string]int)
	for rawStem, counts := range stemSurface {
		canon := canonicalStem(rawStem, canonicalMap)
		dst, ok := mergedSurface[canon]
		if !ok {
			dst = make(map[string]int)
			mergedSurface[canon] = dst
		}
		for word, cnt := range counts {
			dst[word] += cnt
		}
	}
	stemLabels := make(map[string]string, len(mergedSurface))
	for canon, counts := range mergedSurface {
		bestWord := canon
		bestCnt := -1
		for w, cnt := range counts {
			if cnt > bestCnt || (cnt == bestCnt && len([]rune(w)) < len([]rune(bestWord))) {
				bestWord = w
				bestCnt = cnt
			}
		}
		stemLabels[canon] = bestWord
	}

	docs := make([]docFeatures, len(rawDocs))
	df := make(map[string]int)

	for i, rd := range rawDocs {
		sc := make(map[string]float64)
		tc := make(map[string]float64)
		bigrams := make(map[string]string)

		addWords := func(words []string, weight float64) {
			prevStem := ""
			prevWord := ""
			for _, w := range words {
				st := canonicalStem(StemWord(w), canonicalMap)
				if st == "" {
					prevStem = ""
					prevWord = ""
					continue
				}
				sc[st] += weight
				for _, tri := range ExtractCharTrigrams(w) {
					tc[tri] += weight
				}
				if prevStem != "" && prevStem != st && len([]rune(prevStem)) >= 3 && len([]rune(st)) >= 3 {
					bgKey := prevStem + " " + st
					if _, exists := bigrams[bgKey]; !exists {
						bigrams[bgKey] = prevWord + " " + w
					}
				}
				prevStem = st
				prevWord = w
			}
		}

		addWords(rd.textWords, 1.0)
		addWords(rd.noteWords, 0.7)

		seenTerms := make(map[string]struct{})
		for st := range sc {
			seenTerms["s:"+st] = struct{}{}
		}
		for tri := range tc {
			seenTerms["g:"+tri] = struct{}{}
		}
		for k := range seenTerms {
			df[k]++
		}

		docs[i] = docFeatures{
			quote:         rd.q,
			tagSet:        rd.tagSet,
			stemCounts:    sc,
			trigramCounts: tc,
			bigramStems:   bigrams,
			vector:        make(map[string]float64),
			stemTFIDF:     make(map[string]float64),
		}
	}

	nDocs := float64(len(docs))
	for i := range docs {
		var sqSum float64
		for st, tf := range docs[i].stemCounts {
			key := "s:" + st
			idf := math.Log((nDocs+1.0)/(float64(df[key])+1.0)) + 1.0
			w := (1.0 + math.Log(tf)) * idf
			docs[i].stemTFIDF[st] = w
			docs[i].vector[key] = w
			sqSum += w * w
		}
		for tri, tf := range docs[i].trigramCounts {
			key := "g:" + tri
			idf := math.Log((nDocs+1.0)/(float64(df[key])+1.0)) + 1.0
			w := 0.22 * (1.0 + math.Log(tf)) * idf
			docs[i].vector[key] = w
			sqSum += w * w
		}
		norm := math.Sqrt(sqSum)
		if norm > 0 {
			for k, v := range docs[i].vector {
				docs[i].vector[k] = v / norm
			}
		}
	}

	return docs, stemLabels
}

func buildTypoCanonicalMap(stemFreq map[string]int) map[string]string {
	stems := make([]string, 0, len(stemFreq))
	for st := range stemFreq {
		if len([]rune(st)) >= typoCanonicalMinStemRunes {
			stems = append(stems, st)
		}
	}
	sort.Slice(stems, func(i, j int) bool {
		if stemFreq[stems[i]] != stemFreq[stems[j]] {
			return stemFreq[stems[i]] > stemFreq[stems[j]]
		}
		return stems[i] < stems[j]
	})

	canonMap := make(map[string]string)
	for i, s1 := range stems {
		if _, alreadyMapped := canonMap[s1]; alreadyMapped {
			continue
		}
		r1 := []rune(s1)
		for j := i + 1; j < len(stems); j++ {
			s2 := stems[j]
			if _, alreadyMapped := canonMap[s2]; alreadyMapped {
				continue
			}
			r2 := []rune(s2)
			if len(r1) == 0 || len(r2) == 0 || r1[0] != r2[0] {
				continue
			}
			if DamerauLevenshteinAtMostOne(s1, s2) {
				canonMap[s2] = s1
			}
		}
	}
	return canonMap
}

func canonicalStem(st string, canonMap map[string]string) string {
	if mapped, ok := canonMap[st]; ok {
		return mapped
	}
	return st
}

func cosineSim(a, b map[string]float64) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	var sum float64
	for k, va := range a {
		if vb, ok := b[k]; ok {
			sum += va * vb
		}
	}
	return sum
}

func clusterDocuments(
	docs []docFeatures,
	stemLabels map[string]string,
	matrixRows []models.SemanticMatrixRow,
) ([]models.ReflectionClusterView, []models.SingletonCandidate) {
	n := len(docs)
	if n == 0 {
		return nil, nil
	}

	sim := make([][]float64, n)
	for i := 0; i < n; i++ {
		sim[i] = make([]float64, n)
	}
	for i := 0; i < n; i++ {
		sim[i][i] = 1.0
		for j := i + 1; j < n; j++ {
			s := cosineSim(docs[i].vector, docs[j].vector)
			sim[i][j] = s
			sim[j][i] = s
		}
	}

	// UPGMA agglomerative clustering
	type group struct {
		members []int
	}
	groups := make([]group, n)
	for i := 0; i < n; i++ {
		groups[i] = group{members: []int{i}}
	}

	for len(groups) > 1 {
		bestI, bestJ := -1, -1
		bestAvg := -1.0
		for i := 0; i < len(groups); i++ {
			for j := i + 1; j < len(groups); j++ {
				var total float64
				for _, a := range groups[i].members {
					for _, b := range groups[j].members {
						total += sim[a][b]
					}
				}
				avg := total / float64(len(groups[i].members)*len(groups[j].members))
				combinedLen := len(groups[i].members) + len(groups[j].members)
				reqThreshold := clusterMergeThreshold
				if combinedLen > largeClusterSoftCap {
					reqThreshold = largeClusterMergeThreshold
				}
				if avg >= reqThreshold && avg > bestAvg {
					bestAvg = avg
					bestI = i
					bestJ = j
				}
			}
		}
		if bestI < 0 {
			break
		}
		merged := make([]int, 0, len(groups[bestI].members)+len(groups[bestJ].members))
		merged = append(merged, groups[bestI].members...)
		merged = append(merged, groups[bestJ].members...)
		groups[bestI].members = merged
		groups = append(groups[:bestJ], groups[bestJ+1:]...)
	}

	lowDataByNorm := make(map[string]bool)
	for _, row := range matrixRows {
		if row.Kind == "tag" && row.LowData {
			lowDataByNorm[row.Normalized] = true
		}
	}

	clusters := make([]models.ReflectionClusterView, 0)
	singletons := make([]models.SingletonCandidate, 0)

	for _, g := range groups {
		if len(g.members) == 1 {
			d := docs[g.members[0]]
			kw := topDocKeywords(d, stemLabels, 3)
			tags := sortedTagDisplayNames(d.tagSet)
			lowNotice := ""
			for norm := range d.tagSet {
				if lowDataByNorm[norm] {
					lowNotice = "Пока мало данных для устойчивых выводов"
					break
				}
			}
			singletons = append(singletons, models.SingletonCandidate{
				QuoteID:       d.quote.ID,
				Text:          d.quote.Text,
				Role:          d.quote.Role,
				Tags:          tags,
				Keywords:      kw,
				LowDataNotice: lowNotice,
			})
			continue
		}

		// Multi-quote cluster
		memberDocs := make([]docFeatures, len(g.members))
		for k, idx := range g.members {
			memberDocs[k] = docs[idx]
		}

		// Medoid selection
		medoidIdx := g.members[0]
		bestMedoidScore := -1.0
		var pairSum float64
		var pairCount int
		for _, i := range g.members {
			var score float64
			for _, j := range g.members {
				if i == j {
					continue
				}
				score += sim[i][j]
				if i < j {
					pairSum += sim[i][j]
					pairCount++
				}
			}
			avg := score / float64(len(g.members)-1)
			if avg > bestMedoidScore {
				bestMedoidScore = avg
				medoidIdx = i
			}
		}
		conf := 0.0
		if pairCount > 0 {
			conf = math.Round((pairSum/float64(pairCount))*100) / 100
		}

		keywords := topClusterKeywords(memberDocs, stemLabels, 4)
		title := formatClusterTitle(keywords)

		quoteIDs := make([]int64, len(g.members))
		allTagsSet := make(map[string]string)
		for k, idx := range g.members {
			quoteIDs[k] = docs[idx].quote.ID
			for norm, disp := range docs[idx].tagSet {
				allTagsSet[norm] = disp
			}
		}
		tagNames := sortedTagDisplayNames(allTagsSet)
		crossCutting := docsSpanDisjointBuckets(memberDocs)

		insight := fmt.Sprintf("Объединяет %d цитат по ключевым словам: %s.", len(g.members), strings.Join(keywords, ", "))
		if crossCutting {
			insight = fmt.Sprintf("Сквозной кластер (%d цитат) соединяет разные темы: %s.", len(g.members), strings.Join(prefixHash(tagNames), ", "))
		}

		clusters = append(clusters, models.ReflectionClusterView{
			Title:            title,
			Representative:   docs[medoidIdx].quote.Text,
			RepresentativeID: docs[medoidIdx].quote.ID,
			Keywords:         keywords,
			QuoteIDs:         quoteIDs,
			TagNames:         tagNames,
			IsCrossCutting:   crossCutting,
			ConfidenceScore:  conf,
			Insight:          insight,
		})
	}

	sort.SliceStable(clusters, func(i, j int) bool {
		if clusters[i].IsCrossCutting != clusters[j].IsCrossCutting {
			return clusters[i].IsCrossCutting
		}
		if len(clusters[i].QuoteIDs) != len(clusters[j].QuoteIDs) {
			return len(clusters[i].QuoteIDs) > len(clusters[j].QuoteIDs)
		}
		return clusters[i].ConfidenceScore > clusters[j].ConfidenceScore
	})

	return clusters, singletons
}

func docsSpanDisjointBuckets(memberDocs []docFeatures) bool {
	if len(memberDocs) < 2 {
		return false
	}
	unionTags := make(map[string]struct{})
	var intersection map[string]struct{}
	for _, d := range memberDocs {
		for norm := range d.tagSet {
			unionTags[norm] = struct{}{}
		}
		if len(d.tagSet) == 0 {
			continue
		}
		if intersection == nil {
			intersection = make(map[string]struct{}, len(d.tagSet))
			for norm := range d.tagSet {
				intersection[norm] = struct{}{}
			}
		} else {
			for norm := range intersection {
				if _, ok := d.tagSet[norm]; !ok {
					delete(intersection, norm)
				}
			}
		}
	}
	return len(unionTags) >= 2 && len(intersection) == 0
}

func topDocKeywords(d docFeatures, stemLabels map[string]string, limit int) []string {
	type kv struct {
		stem  string
		score float64
	}
	items := make([]kv, 0, len(d.stemTFIDF))
	for st, sc := range d.stemTFIDF {
		items = append(items, kv{stem: st, score: sc})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].score != items[j].score {
			return items[i].score > items[j].score
		}
		return items[i].stem < items[j].stem
	})
	out := make([]string, 0, limit)
	for _, it := range items {
		label := stemLabels[it.stem]
		if label == "" {
			label = it.stem
		}
		out = append(out, label)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func topClusterKeywords(memberDocs []docFeatures, stemLabels map[string]string, limit int) []string {
	sumScores := make(map[string]float64)
	docPresence := make(map[string]int)
	for _, d := range memberDocs {
		for st, sc := range d.stemTFIDF {
			sumScores[st] += sc
			docPresence[st]++
		}
	}
	type kv struct {
		stem     string
		presence int
		score    float64
	}
	items := make([]kv, 0, len(sumScores))
	for st, sc := range sumScores {
		items = append(items, kv{stem: st, presence: docPresence[st], score: sc})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].presence != items[j].presence {
			return items[i].presence > items[j].presence
		}
		if items[i].score != items[j].score {
			return items[i].score > items[j].score
		}
		return items[i].stem < items[j].stem
	})
	out := make([]string, 0, limit)
	for _, it := range items {
		label := stemLabels[it.stem]
		if label == "" {
			label = it.stem
		}
		out = append(out, label)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func formatClusterTitle(keywords []string) string {
	if len(keywords) == 0 {
		return "Смысловой кластер"
	}
	limit := 3
	if len(keywords) < limit {
		limit = len(keywords)
	}
	parts := make([]string, 0, limit)
	for i := 0; i < limit; i++ {
		parts = append(parts, capitalizeFirst(keywords[i]))
	}
	return strings.Join(parts, " · ")
}

func capitalizeFirst(s string) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) == 0 {
		return ""
	}
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

func sortedTagDisplayNames(tagSet map[string]string) []string {
	out := make([]string, 0, len(tagSet))
	for _, disp := range tagSet {
		out = append(out, disp)
	}
	sort.Strings(out)
	return out
}

func prefixHash(tags []string) []string {
	out := make([]string, len(tags))
	for i, t := range tags {
		out[i] = "#" + t
	}
	return out
}

func buildMetaTagProposals(
	quotes []models.Quote,
	tags []models.QuoteTag,
	metaTags []models.MetaTag,
) []models.MetaTagProposal {
	tagByNorm := make(map[string]models.QuoteTag, len(tags))
	tagByID := make(map[int64]models.QuoteTag, len(tags))
	for _, t := range tags {
		tagByNorm[t.NormalizedName] = t
		tagByID[t.ID] = t
	}

	tagQuoteSets := make(map[int64]map[int64]struct{})
	for _, q := range quotes {
		for _, qt := range q.Tags {
			tid := qt.ID
			if tid == 0 {
				if found, ok := tagByNorm[qt.NormalizedName]; ok {
					tid = found.ID
				}
			}
			if tid == 0 {
				continue
			}
			set, ok := tagQuoteSets[tid]
			if !ok {
				set = make(map[int64]struct{})
				tagQuoteSets[tid] = set
			}
			set[q.ID] = struct{}{}
		}
	}

	type edge struct {
		a, b   int64
		co     int
		score  float64
	}
	tagIDs := make([]int64, 0, len(tagQuoteSets))
	for tid := range tagQuoteSets {
		tagIDs = append(tagIDs, tid)
	}
	sort.Slice(tagIDs, func(i, j int) bool { return tagIDs[i] < tagIDs[j] })

	adj := make(map[int64][]edge)
	for i := 0; i < len(tagIDs); i++ {
		for j := i + 1; j < len(tagIDs); j++ {
			idA, idB := tagIDs[i], tagIDs[j]
			setA, setB := tagQuoteSets[idA], tagQuoteSets[idB]
			co := 0
			for qid := range setA {
				if _, ok := setB[qid]; ok {
					co++
				}
			}
			if co < coOccurrenceMinCount {
				continue
			}
			union := len(setA) + len(setB) - co
			minLen := len(setA)
			if len(setB) < minLen {
				minLen = len(setB)
			}
			jaccard := float64(co) / float64(union)
			overlap := float64(co) / float64(minLen)
			if jaccard >= coOccurrenceMinJaccard || overlap >= coOccurrenceMinOverlap {
				conf := math.Round(((jaccard+overlap)/2.0)*100) / 100
				e := edge{a: idA, b: idB, co: co, score: conf}
				adj[idA] = append(adj[idA], e)
				adj[idB] = append(adj[idB], edge{a: idB, b: idA, co: co, score: conf})
			}
		}
	}

	visited := make(map[int64]bool)
	proposals := make([]models.MetaTagProposal, 0)

	for _, startID := range tagIDs {
		if visited[startID] || len(adj[startID]) == 0 {
			continue
		}
		queue := []int64{startID}
		visited[startID] = true
		compIDs := make([]int64, 0, 4)
		maxCo := 0
		var sumScore float64
		edgeCount := 0

		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			compIDs = append(compIDs, cur)
			for _, e := range adj[cur] {
				if e.co > maxCo {
					maxCo = e.co
				}
				sumScore += e.score
				edgeCount++
				if !visited[e.b] {
					visited[e.b] = true
					queue = append(queue, e.b)
				}
			}
		}
		if len(compIDs) < 2 {
			continue
		}

		sort.Slice(compIDs, func(i, j int) bool {
			li, lj := len(tagQuoteSets[compIDs[i]]), len(tagQuoteSets[compIDs[j]])
			if li != lj {
				return li > lj
			}
			return tagByID[compIDs[i]].Name < tagByID[compIDs[j]].Name
		})

		compNames := make([]string, 0, len(compIDs))
		for _, tid := range compIDs {
			if t, ok := tagByID[tid]; ok {
				compNames = append(compNames, t.Name)
			}
		}

		conf := 0.5
		if edgeCount > 0 {
			conf = math.Round((sumScore/float64(edgeCount))*100) / 100
		}

		suggestedName := buildSuggestedMetaTagName(compNames)
		actionType := "create"
		var existingID int64
		existingName := ""
		finalIDs := compIDs
		finalNames := compNames

		// Match against existing umbrella meta-tags for growth / deduplication
		compSet := make(map[int64]struct{}, len(compIDs))
		for _, id := range compIDs {
			compSet[id] = struct{}{}
		}
		bestOverlap := 0
		for _, mt := range metaTags {
			mtSet := make(map[int64]struct{}, len(mt.MemberTagIDs))
			overlap := 0
			for _, mid := range mt.MemberTagIDs {
				mtSet[mid] = struct{}{}
				if _, ok := compSet[mid]; ok {
					overlap++
				}
			}
			if overlap > bestOverlap {
				bestOverlap = overlap
				existingID = mt.ID
				existingName = mt.Name
				allCovered := true
				for _, id := range compIDs {
					if _, ok := mtSet[id]; !ok {
						allCovered = false
						break
					}
				}
				if allCovered {
					actionType = "grouped"
					suggestedName = mt.Name
					finalIDs = append([]int64{}, mt.MemberTagIDs...)
				} else {
					actionType = "expand"
					suggestedName = mt.Name
					unionIDs := make([]int64, 0, len(mt.MemberTagIDs)+len(compIDs))
					seenU := make(map[int64]struct{})
					for _, id := range mt.MemberTagIDs {
						if _, ok := seenU[id]; !ok {
							seenU[id] = struct{}{}
							unionIDs = append(unionIDs, id)
						}
					}
					for _, id := range compIDs {
						if _, ok := seenU[id]; !ok {
							seenU[id] = struct{}{}
							unionIDs = append(unionIDs, id)
						}
					}
					finalIDs = unionIDs
				}
			}
		}
		if actionType != "create" {
			finalNames = make([]string, 0, len(finalIDs))
			for _, id := range finalIDs {
				if t, ok := tagByID[id]; ok {
					finalNames = append(finalNames, t.Name)
				}
			}
		}

		rationale := fmt.Sprintf(
			"Теги %s встречаются вместе в %d цитатах (исходные частные теги сохранятся).",
			strings.Join(prefixHash(compNames), " и "),
			maxCo,
		)
		if actionType == "expand" {
			rationale = fmt.Sprintf(
				"Существующий зонтик «%s» можно расширить за счёт совстречающихся тегов (%d совместных цитат).",
				existingName, maxCo,
			)
		} else if actionType == "grouped" {
			rationale = fmt.Sprintf("Уже объединены под зонтиком «%s».", existingName)
		}

		proposals = append(proposals, models.MetaTagProposal{
			SuggestedName:       suggestedName,
			MemberTagIDs:        finalIDs,
			MemberTagNames:      finalNames,
			CoOccurrenceCount:   maxCo,
			Confidence:          conf,
			Rationale:           rationale,
			ActionType:          actionType,
			ExistingMetaTagID:   existingID,
			ExistingMetaTagName: existingName,
		})
	}

	sort.SliceStable(proposals, func(i, j int) bool {
		if proposals[i].CoOccurrenceCount != proposals[j].CoOccurrenceCount {
			return proposals[i].CoOccurrenceCount > proposals[j].CoOccurrenceCount
		}
		return proposals[i].Confidence > proposals[j].Confidence
	})
	return proposals
}

func buildSuggestedMetaTagName(names []string) string {
	if len(names) == 0 {
		return "Новый метатег"
	}
	if len(names) == 1 {
		return capitalizeFirst(names[0])
	}
	if len(names) == 2 {
		return capitalizeFirst(names[0]) + " и " + strings.ToLower(names[1])
	}
	return capitalizeFirst(names[0]) + ", " + strings.ToLower(names[1]) + " и др."
}

func buildSemanticMatrix(
	quotes []models.Quote,
	tags []models.QuoteTag,
	metaTags []models.MetaTag,
) []models.SemanticMatrixRow {
	tagByNorm := make(map[string]models.QuoteTag, len(tags))
	tagByID := make(map[int64]models.QuoteTag, len(tags))
	for _, t := range tags {
		tagByNorm[t.NormalizedName] = t
		tagByID[t.ID] = t
	}

	// Collect quotes per tag normalized name
	quotesByTag := make(map[string][]models.Quote)
	displayByTag := make(map[string]string)
	for _, t := range tags {
		displayByTag[t.NormalizedName] = t.Name
		quotesByTag[t.NormalizedName] = nil
	}
	for _, q := range quotes {
		seenInQuote := make(map[string]struct{})
		for _, qt := range q.Tags {
			norm := qt.NormalizedName
			if norm == "" {
				norm = models.NormalizeTagName(qt.Name)
			}
			if norm == "" {
				continue
			}
			if _, dup := seenInQuote[norm]; dup {
				continue
			}
			seenInQuote[norm] = struct{}{}
			if _, ok := displayByTag[norm]; !ok {
				displayByTag[norm] = qt.Name
			}
			quotesByTag[norm] = append(quotesByTag[norm], q)
		}
	}

	rows := make([]models.SemanticMatrixRow, 0, len(metaTags)+len(quotesByTag))

	// MetaTag rows (deduplicating quotes across member tags)
	for _, mt := range metaTags {
		memberNorms := make(map[string]struct{})
		memberLabels := make([]string, 0, len(mt.MemberTagIDs))
		for _, tid := range mt.MemberTagIDs {
			if t, ok := tagByID[tid]; ok {
				memberNorms[t.NormalizedName] = struct{}{}
				memberLabels = append(memberLabels, "#"+t.Name)
			}
		}
		var memberQuotes []models.Quote
		for _, q := range quotes {
			for _, qt := range q.Tags {
				norm := qt.NormalizedName
				if norm == "" {
					norm = models.NormalizeTagName(qt.Name)
				}
				if _, ok := memberNorms[norm]; ok {
					memberQuotes = append(memberQuotes, q)
					break
				}
			}
		}
		row := evaluateMatrixRow(
			fmt.Sprintf("metatag:%d", mt.ID),
			"metatag",
			"🌐 "+mt.Name,
			mt.NormalizedName,
			mt.ID,
			memberLabels,
			memberQuotes,
		)
		rows = append(rows, row)
	}

	// Private Tag rows
	tagRows := make([]models.SemanticMatrixRow, 0, len(quotesByTag))
	for norm, tQuotes := range quotesByTag {
		disp := displayByTag[norm]
		if disp == "" {
			disp = norm
		}
		prefix := "#"
		if t, ok := tagByNorm[norm]; ok && t.IsAnchor {
			prefix = "🏷️ #"
		}
		tagRows = append(tagRows, evaluateMatrixRow(
			"tag:"+norm,
			"tag",
			prefix+disp,
			norm,
			0,
			nil,
			tQuotes,
		))
	}

	sort.SliceStable(tagRows, func(i, j int) bool {
		if tagRows[i].Total != tagRows[j].Total {
			return tagRows[i].Total > tagRows[j].Total
		}
		return tagRows[i].Normalized < tagRows[j].Normalized
	})

	rows = append(rows, tagRows...)
	return rows
}

func evaluateMatrixRow(
	key, kind, label, normalized string,
	metaTagID int64,
	memberTags []string,
	quotes []models.Quote,
) models.SemanticMatrixRow {
	y, g, r := 0, 0, 0
	for _, q := range quotes {
		switch q.Role {
		case models.QuoteRoleGreen:
			g++
		case models.QuoteRoleRed:
			r++
		default:
			y++
		}
	}
	total := len(quotes)
	row := models.SemanticMatrixRow{
		Key:         key,
		Kind:        kind,
		Label:       label,
		Normalized:  normalized,
		MetaTagID:   metaTagID,
		MemberTags:  memberTags,
		Total:       total,
		YellowCount: y,
		GreenCount:  g,
		RedCount:    r,
		EmptyRoles:  []string{},
	}

	if total < lowDataTagThreshold {
		row.LowData = true
		row.SkewSeverity = "low_data"
		row.LowDataNotice = "Пока мало данных для устойчивых выводов"
		row.AlertMessage = fmt.Sprintf("Пока мало данных для устойчивых выводов (цитат: %d, нужно от %d)", total, lowDataTagThreshold)
		return row
	}

	if y == 0 {
		row.EmptyRoles = append(row.EmptyRoles, models.QuoteRoleYellow)
	}
	if g == 0 {
		row.EmptyRoles = append(row.EmptyRoles, models.QuoteRoleGreen)
	}
	if r == 0 {
		row.EmptyRoles = append(row.EmptyRoles, models.QuoteRoleRed)
	}

	if len(row.EmptyRoles) > 0 {
		row.HasSkew = true
		row.SkewSeverity = "warning"
		var parts []string
		if r == 0 {
			parts = append(parts, "пустая красная ячейка (0 🔴 Спорно/«Против»)")
		}
		if g == 0 {
			parts = append(parts, "пустая зелёная ячейка (0 🟢 Факты/«За»)")
		}
		if y == 0 {
			parts = append(parts, "пустая жёлтая ячейка (0 🟡 Цитаты/Контекст)")
		}
		row.AlertMessage = fmt.Sprintf("Заметен перекос: %s при %d записях", strings.Join(parts, "; "), total)
		return row
	}

	maxCnt := y
	if g > maxCnt {
		maxCnt = g
	}
	if r > maxCnt {
		maxCnt = r
	}
	if total >= 5 && float64(maxCnt)/float64(total) >= 0.75 {
		row.HasSkew = true
		row.SkewSeverity = "warning"
		row.AlertMessage = fmt.Sprintf("Сильный уклон в одну роль (%d из %d записей)", maxCnt, total)
		return row
	}

	row.SkewSeverity = "balanced"
	row.AlertMessage = "Сбалансированная выборка по всем трём ролям"
	return row
}

func detectCrossCuttingAxes(
	docs []docFeatures,
	clusters []models.ReflectionClusterView,
	stemLabels map[string]string,
) []models.CrossCuttingAxis {
	docByID := make(map[int64]docFeatures, len(docs))
	for _, d := range docs {
		docByID[d.quote.ID] = d
	}

	type axisCandidate struct {
		title       string
		keywords    []string
		quoteIDs    []int64
		buckets     []string
		rep         string
		description string
		score       float64
		priority    int // 2 = cross-cutting cluster / bigram, 1 = broad unigram
	}
	candidates := make([]axisCandidate, 0)

	// Signal 1: cross-cutting clusters already discovered by UPGMA
	for _, c := range clusters {
		if !c.IsCrossCutting {
			continue
		}
		memberDocs := make([]docFeatures, 0, len(c.QuoteIDs))
		for _, qid := range c.QuoteIDs {
			if d, ok := docByID[qid]; ok {
				memberDocs = append(memberDocs, d)
			}
		}
		buckets := distinctBucketLabels(memberDocs)
		if len(buckets) < 2 {
			continue
		}
		candidates = append(candidates, axisCandidate{
			title:       c.Title,
			keywords:    append([]string{}, c.Keywords...),
			quoteIDs:    append([]int64{}, c.QuoteIDs...),
			buckets:     buckets,
			rep:         c.Representative,
			description: fmt.Sprintf("Сквозной мотив (%s) объединяет %d корзин: %s.", strings.Join(c.Keywords, ", "), len(buckets), strings.Join(buckets, " · ")),
			score:       float64(len(buckets))*2.8 + float64(len(c.QuoteIDs))*1.1 + c.ConfidenceScore,
			priority:    2,
		})
	}

	// Signal 2: bridging stemmed bigrams and stems across disjoint tag buckets
	bigramQuotes := make(map[string][]int)
	bigramPhrase := make(map[string]string)
	stemQuotes := make(map[string][]int)

	for idx, d := range docs {
		for bg, phrase := range d.bigramStems {
			bigramQuotes[bg] = append(bigramQuotes[bg], idx)
			if _, ok := bigramPhrase[bg]; !ok {
				bigramPhrase[bg] = phrase
			}
		}
		for st := range d.stemCounts {
			if len([]rune(st)) < 4 {
				continue
			}
			stemQuotes[st] = append(stemQuotes[st], idx)
		}
	}

	evaluateTerm := func(idxs []int, label string, keywords []string, isBigram bool) {
		if len(idxs) < 2 {
			return
		}
		memberDocs := make([]docFeatures, len(idxs))
		qids := make([]int64, len(idxs))
		for i, idx := range idxs {
			memberDocs[i] = docs[idx]
			qids[i] = docs[idx].quote.ID
		}
		if !docsSpanDisjointBuckets(memberDocs) {
			return
		}
		buckets := distinctBucketLabels(memberDocs)
		if len(buckets) < 2 {
			return
		}
		// Require unigrams across only 2 buckets to appear in at least 3 quotes to suppress incidental single-word noise
		if !isBigram && len(buckets) < 3 && len(qids) < 3 {
			return
		}
		bonus := 0.0
		prio := 1
		if isBigram {
			bonus = 2.5
			prio = 2
		}
		rep := pickRepresentativeExcerpt(memberDocs)
		candidates = append(candidates, axisCandidate{
			title:       capitalizeFirst(label),
			keywords:    keywords,
			quoteIDs:    qids,
			buckets:     buckets,
			rep:         rep,
			description: fmt.Sprintf("Мотив «%s» проходит через %d независимых тем (%s) в %d цитатах.", capitalizeFirst(label), len(buckets), strings.Join(buckets, " · "), len(qids)),
			score:       float64(len(buckets))*2.4 + float64(len(qids))*0.85 + bonus,
			priority:    prio,
		})
	}

	for bg, idxs := range bigramQuotes {
		parts := strings.SplitN(bg, " ", 2)
		kw := make([]string, 0, 2)
		for _, p := range parts {
			if lbl := stemLabels[p]; lbl != "" {
				kw = append(kw, lbl)
			} else {
				kw = append(kw, p)
			}
		}
		evaluateTerm(idxs, bigramPhrase[bg], kw, true)
	}

	for st, idxs := range stemQuotes {
		lbl := stemLabels[st]
		if lbl == "" {
			lbl = st
		}
		evaluateTerm(idxs, lbl, []string{lbl}, false)
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].priority != candidates[j].priority {
			return candidates[i].priority > candidates[j].priority
		}
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		return len(candidates[i].quoteIDs) > len(candidates[j].quoteIDs)
	})

	// Deduplicate highly overlapping quote sets, keeping strongest/most specific axes
	axes := make([]models.CrossCuttingAxis, 0)
	for _, cand := range candidates {
		if hasHighQuoteOverlap(cand.quoteIDs, axes) {
			continue
		}
		conf := math.Min(0.98, math.Round((cand.score/12.0)*100)/100)
		if conf < 0.35 {
			conf = 0.35
		}
		axes = append(axes, models.CrossCuttingAxis{
			Title:          cand.title,
			Keywords:       cand.keywords,
			BucketLabels:   cand.buckets,
			QuoteIDs:       cand.quoteIDs,
			Representative: cand.rep,
			Description:    cand.description,
			Confidence:     conf,
		})
		if len(axes) >= 8 {
			break
		}
	}
	return axes
}

func distinctBucketLabels(memberDocs []docFeatures) []string {
	// Collapse exact co-occurring tag signatures per quote into clean bucket labels
	seenSig := make(map[string]struct{})
	labels := make([]string, 0)
	for _, d := range memberDocs {
		if len(d.tagSet) == 0 {
			continue
		}
		names := sortedTagDisplayNames(d.tagSet)
		sig := strings.Join(prefixHash(names), " + ")
		if _, ok := seenSig[sig]; ok {
			continue
		}
		seenSig[sig] = struct{}{}
		labels = append(labels, sig)
	}
	sort.Strings(labels)
	return labels
}

func pickRepresentativeExcerpt(memberDocs []docFeatures) string {
	best := ""
	bestScore := -1
	for _, d := range memberDocs {
		l := len([]rune(d.quote.Text))
		// Prefer concise, complete medium-length sentence
		score := l
		if l > 180 {
			score = 180 - (l - 180)/2
		}
		if score > bestScore {
			bestScore = score
			best = d.quote.Text
		}
	}
	return best
}

func hasHighQuoteOverlap(qids []int64, existing []models.CrossCuttingAxis) bool {
	setA := make(map[int64]struct{}, len(qids))
	for _, id := range qids {
		setA[id] = struct{}{}
	}
	for _, ax := range existing {
		inter := 0
		for _, id := range ax.QuoteIDs {
			if _, ok := setA[id]; ok {
				inter++
			}
		}
		minLen := len(qids)
		if len(ax.QuoteIDs) < minLen {
			minLen = len(ax.QuoteIDs)
		}
		if minLen > 0 && float64(inter)/float64(minLen) >= 0.65 {
			return true
		}
	}
	return false
}

func buildOverviewText(s models.ReflectionSummary) string {
	if !s.HasEnoughData {
		return fmt.Sprintf("Проанализировано записей: %d. Пока мало данных для устойчивых выводов — продолжайте собирать цитаты по темам.", s.QuotesScanned)
	}
	skewCount := 0
	lowTagCount := 0
	for _, row := range s.MatrixRows {
		if row.Kind != "tag" {
			continue
		}
		if row.HasSkew {
			skewCount++
		}
		if row.LowData {
			lowTagCount++
		}
	}
	parts := []string{
		fmt.Sprintf("Проанализировано %d цитат по %d тегам", s.QuotesScanned, s.TagsScanned),
		fmt.Sprintf("найдено кластеров: %d", len(s.Clusters)),
	}
	if len(s.MetaTagProposals) > 0 {
		parts = append(parts, fmt.Sprintf("предложений метатегов: %d", len(s.MetaTagProposals)))
	}
	if len(s.CrossCuttingAxes) > 0 {
		parts = append(parts, fmt.Sprintf("сквозных осей: %d", len(s.CrossCuttingAxes)))
	}
	if skewCount > 0 {
		parts = append(parts, fmt.Sprintf("перекосов в матрице: %d", skewCount))
	}
	if lowTagCount > 0 {
		parts = append(parts, fmt.Sprintf("тем с малым числом записей: %d", lowTagCount))
	}
	return strings.Join(parts, " · ") + "."
}
