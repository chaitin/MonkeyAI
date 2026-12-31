package kb

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/jackc/pgx/v5"
)

func (s *Service) searchFor(ctx context.Context, actor string, accessible []resource.Object, input SearchInput) (SearchResponse, error) {
	if actor == "" {
		return SearchResponse{}, resource.NotFound
	}
	normalized, err := normalizeSearchInput(input)
	if err != nil {
		return SearchResponse{}, err
	}
	byID := make(map[string]resource.Object, len(accessible))
	for _, item := range accessible {
		byID[item.String("id")] = item
	}
	ids := append([]string(nil), normalized.KbIDs...)
	if len(ids) == 0 {
		for id := range byID {
			ids = append(ids, id)
		}
		sort.Strings(ids)
	}
	if len(ids) > 50 {
		return SearchResponse{}, resource.Invalid("kb_ids 不能超过 50 个")
	}
	if len(ids) == 0 {
		return emptySearchResponse(normalized), nil
	}
	for _, id := range ids {
		if byID[id] == nil {
			return SearchResponse{}, resource.NotFound
		}
	}

	queryTokens := tokenizeText(normalized.Query)
	if queryTokens == "" {
		return SearchResponse{}, resource.Invalid("检索问题未生成可检索词")
	}
	terms := strings.Fields(queryTokens)
	decisions := map[string]channelDecision{}
	configs := map[string]FusionConfig{}
	warnings := []string{}
	degraded := false
	modelVectors := map[string][]float64{}
	modelErrors := map[string]error{}

	for _, id := range ids {
		item := byID[id]
		decision := resolveChannels(item)
		if s.external != nil && s.external.ReadDisabled {
			decision = channelDecision{mode: SearchModeLexical, channels: []string{ChannelLexical}, degraded: true, warnings: []string{"vector_channel_failed"}}
		}
		configs[id] = kbFusionConfig(item)
		warnings = append(warnings, decision.warnings...)
		degraded = degraded || decision.degraded
		if !containsString(decision.channels, ChannelVector) {
			decisions[id] = decision
			continue
		}

		modelID := strings.TrimSpace(item.String("embedding_model_id"))
		vector, ok := modelVectors[modelID]
		if !ok && modelErrors[modelID] == nil {
			if s.models == nil {
				modelErrors[modelID] = embeddingNotConfigured()
			} else {
				result, embedErr := s.models.EmbedText(ctx, modelID, normalized.Query)
				if embedErr != nil {
					modelErrors[modelID] = embedErr
				} else if formatErr := kbstore.ValidateVector(result.Vector, int(objectInt64(item["embedding_dimension"]))); formatErr != nil {
					modelErrors[modelID] = formatErr
				} else {
					vector = result.Vector
					modelVectors[modelID] = vector
				}
			}
		}
		if embedErr := modelErrors[modelID]; embedErr != nil {
			decision.channels = removeString(decision.channels, ChannelVector)
			if len(decision.channels) == 0 {
				return SearchResponse{}, resource.InvalidCode("vector_unavailable", "向量通道不可用: "+embedErr.Error()).WithCause(embedErr)
			}
			decision.degraded = true
			decision.warnings = append(decision.warnings, "vector_channel_failed")
			decision.mode = SearchModeLexical
			warnings = append(warnings, "vector_channel_failed")
			degraded = true
		}
		decisions[id] = decision
	}

	queries := pgkb.Live(s.store.Pool)
	if s.external != nil {
		queries = pgkb.External(s.store.Pool)
	}
	type candidates struct {
		book, channel string
		hits          []kbstore.Hit
	}
	var groups []candidates
	ranked := []rankedChannel{}
	used := map[string]bool{}
	for _, id := range ids {
		item := byID[id]
		decision := decisions[id]
		for _, channel := range decision.channels {
			var hits []kbstore.Hit
			switch channel {
			case ChannelLexical:
				hits, err = queries.TextHits(ctx, kbstore.TextQuery{KBID: id, Terms: terms, FileTypes: normalized.FileTypes, Limit: defaultSearchCandidate})
				if err != nil {
					return SearchResponse{}, err
				}
			case ChannelVector:
				modelID := strings.TrimSpace(item.String("embedding_model_id"))
				vector := modelVectors[modelID]
				if s.external != nil {
					scope, scopeErr := queries.Scope(ctx, s.external.Namespace, id)
					if scopeErr != nil && !errors.Is(scopeErr, pgx.ErrNoRows) {
						return SearchResponse{}, scopeErr
					}
					if scopeErr != nil || scope.ModelID != modelID || scope.Dimension != len(vector) {
						err = kbstore.ErrExternal
					} else {
						hits, err = s.external.Index.Search(ctx, kbstore.VectorQuery{Scope: scope, Vector: vector, FileTypes: normalized.FileTypes, Limit: defaultSearchCandidate})
						if ctx.Err() != nil {
							return SearchResponse{}, ctx.Err()
						}
						hits = kbstore.FilterPoints(scope, hits)
					}
				} else {
					var encoded string
					encoded, err = formatVector(vector)
					if err == nil {
						hits, err = queries.LocalHits(ctx, id, modelID, encoded, normalized.FileTypes, defaultSearchCandidate)
					}
				}
				if err != nil {
					if s.external == nil {
						return SearchResponse{}, err
					}
					decision.channels = removeString(decision.channels, ChannelVector)
					decision.degraded = true
					decision.warnings = append(decision.warnings, "vector_channel_failed")
					decision.mode = modeForChannels(decision.channels)
					warnings = append(warnings, "vector_channel_failed")
					continue
				}
			}
			used[channel] = true
			if len(hits) > 0 {
				groups = append(groups, candidates{id, channel, hits})
			}
		}
		decisions[id] = decision
		degraded = degraded || decision.degraded
	}
	if len(groups) > 0 {
		err = catalogStore{s.store.Pool}.Snapshot(ctx, func(v catalogView) error {
			if err := checkSearch(ctx, v, actor, ids); err != nil {
				return err
			}
			for _, g := range groups {
				rows, err := v.Resolve(ctx, g.book, g.hits, normalized.FileTypes, s.external != nil)
				if err != nil {
					return err
				}
				items := make([]resource.Object, len(rows))
				for i, item := range rows {
					items[i] = resource.Object(item)
				}
				if len(items) > 0 {
					ranked = append(ranked, rankedChannel{kbID: g.book, channel: g.channel, items: items})
				}
			}
			return nil
		})
		if err != nil {
			return SearchResponse{}, err
		}
	}
	channelsUsed := make([]string, 0, 2)
	for _, channel := range []string{ChannelLexical, ChannelVector} {
		if used[channel] {
			channelsUsed = append(channelsUsed, channel)
		}
	}
	if len(channelsUsed) == 0 {
		return SearchResponse{
			Query:         normalized.Query,
			RetrievalMode: effectiveModeForDecisions(decisions),
			ChannelsUsed:  channelsUsed,
			Fusion:        fusionPayload(configs, ids),
			Degraded:      degraded,
			Warnings:      uniqueStrings(warnings),
			Items:         []resource.Object{},
		}, nil
	}
	items := fuseRankedChannels(ranked, configs)
	items = limitPerDocument(items, normalized.TopK)
	for _, result := range items {
		if imageFileType(result.String("file_type")) && result.Bool("has_original") {
			doc, err := readOriginal(ctx, pgkb.Read(s.store.Pool), result.String("kb_id"), result.String("document_id"))
			if err != nil {
				return SearchResponse{}, err
			}
			storage, ok := s.storage.(ImportStorage)
			if ok && doc.String("storage_key") != "" {
				name, _, _, err := storage.OriginalInfo(ctx, doc.String("storage_key"))
				if err == nil {
					meta := originalImageMetadata(doc, false)
					meta["file_name"] = name
					result["image"] = meta
				}
			}
		}
	}
	if len(normalized.Filters) > 0 {
		warnings = append(warnings, "filters_not_applied")
	}
	return SearchResponse{
		Query:         normalized.Query,
		RetrievalMode: modeForChannels(channelsUsed),
		ChannelsUsed:  channelsUsed,
		Fusion:        fusionPayload(configs, ids),
		Degraded:      degraded,
		Warnings:      uniqueStrings(warnings),
		Items:         items,
	}, nil
}

func emptySearchResponse(input SearchInput) SearchResponse {
	return SearchResponse{
		Query:         input.Query,
		RetrievalMode: SearchModeLexical,
		ChannelsUsed:  []string{},
		Fusion:        fusionPayload(nil, nil),
		Warnings:      []string{},
		Items:         []resource.Object{},
	}
}

func modeForChannels(channels []string) string {
	if len(channels) == 0 {
		return SearchModeLexical
	}
	if len(channels) > 1 {
		return SearchModeHybrid
	}
	return channels[0]
}

func effectiveModeForDecisions(decisions map[string]channelDecision) string {
	used := map[string]bool{}
	for _, decision := range decisions {
		for _, channel := range decision.channels {
			used[channel] = true
		}
	}
	channels := make([]string, 0, len(used))
	for _, channel := range []string{ChannelLexical, ChannelVector} {
		if used[channel] {
			channels = append(channels, channel)
		}
	}
	return modeForChannels(channels)
}
