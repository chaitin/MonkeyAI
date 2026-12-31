package kb

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/jackc/pgx/v5"
)

type adminSaveInput struct {
	actor, id, match string
	fields           resource.Object
}

type savePlan struct {
	target    pgkb.SaveTarget
	patch     kbstore.ResourcePatch
	action    string
	relations relationWriter
}

func authorizeAdminSave(ctx context.Context, tx adminTx, in adminSaveInput) (savePlan, error) {
	if !adminActor(ctx, in.actor) {
		return savePlan{}, resource.NotFound
	}
	target, err := tx.LockSave(ctx, in.actor, in.id)
	if err != nil {
		return savePlan{}, err
	}
	if target.Role != "admin" {
		return savePlan{}, resource.NotFound
	}
	current := target.Current
	if in.id != "" {
		if current.OwnershipType != "system" {
			return savePlan{}, resource.Invalid("个人资源仅允许治理删除")
		}
		err := tx.RequireEditable(ctx)
		imported := errors.Is(err, resource.ImportedReadOnly)
		if err != nil && !imported {
			return savePlan{}, err
		}
		if in.match == "" {
			return savePlan{}, resource.Reject(428, "precondition_required", "更新需要 If-Match")
		}
		if in.match != fmt.Sprintf(`"%d"`, current.Revision) {
			return savePlan{}, resource.Conflict
		}
		if imported {
			return planOverride(target, in.fields)
		}
	}
	name, err := saveName(in.fields.String("name"))
	if err != nil {
		return savePlan{}, err
	}
	fields := resource.Object{"name": name}
	for _, key := range []string{"description", "enabled", "fusion_config"} {
		if value, ok := in.fields[key]; ok {
			fields[key] = value
		}
	}
	var old resource.Object
	if in.id != "" {
		old, err = resourceObject(current, nil)
		if err != nil {
			return savePlan{}, err
		}
	}
	if err = validateSave(ctx, target, fields, old); err != nil {
		return savePlan{}, err
	}
	patch, err := resourcePatch(fields)
	if err != nil {
		return savePlan{}, err
	}
	return savePlan{target: target, patch: patch, action: "save", relations: tx}, nil
}

func validateSave(ctx context.Context, writer pgkb.SaveWriter, fields, old resource.Object) error {
	var modelID string
	var dimension int
	if old == nil {
		var err error
		modelID, dimension, err = writer.DefaultEmbedding(ctx)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	return validateFields(fields, old, modelID, dimension)
}

func saveName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 200 {
		return "", resource.Invalid("名称不能为空且不能超过 200 字节")
	}
	return name, nil
}

func planOverride(target pgkb.SaveTarget, in resource.Object) (savePlan, error) {
	for k := range in {
		if k != "id" && k != "name" && k != "description" {
			return savePlan{}, resource.Invalid("资源包导入的资源不允许修改字段：" + k)
		}
	}
	changes := resource.Object{}
	if raw, ok := in["name"]; ok {
		name, ok := raw.(string)
		if !ok {
			return savePlan{}, resource.Invalid("名称必须为字符串")
		}
		name, err := saveName(name)
		if err != nil {
			return savePlan{}, err
		}
		if name != target.Current.Name {
			changes["name"] = name
		}
	}
	if raw, ok := in["description"]; ok {
		description, ok := raw.(string)
		if !ok {
			return savePlan{}, resource.Invalid("描述必须为字符串")
		}
		if description != target.Current.Description {
			changes["description"] = description
		}
	}
	if len(changes) == 0 {
		return savePlan{target: target}, nil
	}
	patch, err := resourcePatch(changes)
	if err != nil {
		return savePlan{}, err
	}
	return savePlan{target: target, patch: patch, action: "override"}, nil
}

func writeAdminSave(ctx context.Context, plan savePlan, in adminSaveInput) error {
	if plan.action == "" {
		return nil
	}
	target := plan.target
	if err := target.Save(ctx, plan.patch); err != nil {
		return err
	}
	if plan.action == "override" {
		return nil
	}
	if raw, ok := in.fields["grants"]; ok {
		if err := plan.relations.SaveGrants(ctx, raw); err != nil {
			return err
		}
	}
	if avatar, ok := in.fields[avatarChangeKey].(*avatarChange); ok {
		avatar.old = target.Current.AvatarKey
	}
	return saveAvatarAndTags(ctx, target, plan.relations, in.fields)
}

func saveAvatarAndTags(ctx context.Context, target pgkb.SaveWriter, tags tagWriter, fields resource.Object) error {
	if avatar, ok := fields[avatarChangeKey].(*avatarChange); ok {
		if err := target.SetAvatar(ctx, avatar.key); err != nil {
			return err
		}
	}
	if raw, ok := fields["tag_ids"]; ok {
		return tags.SaveTags(ctx, raw)
	}
	return nil
}

func finishAdminSave(ctx context.Context, tx adminTx, plan savePlan) (string, error) {
	if plan.action == "" {
		return plan.target.Current.ID, nil
	}
	return tx.Audit(ctx, plan.action)
}
