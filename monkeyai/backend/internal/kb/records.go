package kb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
)

func resourceObject(k kbstore.Resource, err error) (resource.Object, error) {
	if err != nil {
		return nil, err
	}
	var fusion any
	if err := json.Unmarshal(k.FusionConfig, &fusion); err != nil {
		return nil, err
	}
	const stamp = "2006-01-02T15:04:05.999999-07:00"
	item := resource.Object{
		"id": k.ID, "name": k.Name, "description": k.Description, "ownership_type": k.OwnershipType,
		"owner_user_id": k.OwnerUserID, "created_by_user_id": k.CreatedBy, "enabled": k.Enabled, "revision": float64(k.Revision),
		"embedding_model_id": nil, "embedding_dimension": nil, "fusion_config": fusion, "avatar_s3_key": k.AvatarKey,
		"created_at": k.CreatedAt.UTC().Format(stamp), "updated_at": k.UpdatedAt.UTC().Format(stamp),
	}
	if k.EmbeddingModelID != nil {
		item["embedding_model_id"] = *k.EmbeddingModelID
	}
	if k.EmbeddingDimension != nil {
		item["embedding_dimension"] = float64(*k.EmbeddingDimension)
	}
	return item, nil
}

func memberItem(ctx context.Context, v catalogView, row kbstore.Resource, p Permissions) (resource.Object, error) {
	if !p.CanRead {
		return nil, resource.NotFound
	}
	item, err := resourceItem(ctx, v, row)
	if err != nil {
		return nil, err
	}
	item["permissions"] = p
	return item, nil
}

func resourceItem(ctx context.Context, v catalogView, row kbstore.Resource) (resource.Object, error) {
	counts, err := v.Summaries(ctx, []string{row.ID})
	if err != nil {
		return nil, err
	}
	return projectResource(ctx, v, row, counts[row.ID])
}

func projectResource(ctx context.Context, v catalogView, row kbstore.Resource, counts kbstore.IndexCounts) (resource.Object, error) {
	item, err := resourceObject(row, nil)
	if err != nil {
		return nil, err
	}
	if err = v.Relations(ctx, item); err != nil {
		return nil, err
	}
	applyIndexSummary(item, counts)
	delete(item, "owner_user_id")
	delete(item, "avatar_s3_key")
	return item, nil
}

func resourceText(in resource.Object, key string) kbstore.ResourceField[string] {
	value, set := in[key]
	f := kbstore.ResourceField[string]{Set: set}
	if value != nil {
		f.Value = new(in.String(key))
	}
	return f
}

func resourcePatch(in resource.Object) (kbstore.ResourcePatch, error) {
	p := kbstore.ResourcePatch{
		Name: resourceText(in, "name"), Description: resourceText(in, "description"),
		EmbeddingModelID: resourceText(in, "embedding_model_id"),
	}
	if deref(p.EmbeddingModelID.Value) == "" {
		p.EmbeddingModelID.Value = nil
	}
	dim, set := in["embedding_dimension"]
	p.EmbeddingDimension.Set = set
	if dim != nil && dim != "" {
		if n, ok := dim.(int); ok {
			if int(int32(n)) != n {
				return p, strconv.ErrRange
			}
			p.EmbeddingDimension.Value = new(int32(n))
		} else {
			n, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(dim)), 10, 32)
			if err != nil {
				return p, err
			}
			p.EmbeddingDimension.Value = new(int32(n))
		}
	}
	enabled, set := in["enabled"]
	p.Enabled.Set = set
	if v, ok := enabled.(bool); ok {
		p.Enabled.Value = &v
	} else if enabled != nil {
		switch strings.ToLower(strings.TrimSpace(fmt.Sprint(enabled))) {
		case "true", "tru", "tr", "t", "yes", "ye", "y", "on", "1":
			p.Enabled.Value = new(true)
		case "false", "fals", "fal", "fa", "f", "no", "n", "off", "of", "0":
			p.Enabled.Value = new(false)
		default:
			return p, errors.New("知识库启用状态无效")
		}
	}
	if config, ok := in["fusion_config"]; ok {
		raw, err := json.Marshal(config)
		if err != nil {
			return p, err
		}
		p.FusionConfig = raw
	}
	return p, nil
}
