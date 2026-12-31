package kb

import (
	"context"
	"fmt"
	"maps"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/usecase"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"github.com/jackc/pgx/v5"
)

type memberSaveInput struct {
	actor, id, match string
	fields           resource.Object
}

type memberSavePlan struct {
	id                     string
	create                 bool
	tags                   tagWriter
	writer                 pgkb.SaveWriter
	patch                  kbstore.ResourcePatch
	fields, summary, draft resource.Object
}

func (s *Service) memberSaveCommand(store catalogStore) usecase.Handler[memberSaveInput, resource.Object] {
	cmd := usecase.Command(store.WithinMemberSave, authorizeMemberSave, writeMemberSave, finishMemberSave)
	return func(ctx context.Context, in memberSaveInput) (resource.Object, error) {
		result, err := cmd(ctx, in)
		if err != nil || resource.Pending(result) {
			return result, err
		}
		return s.readOwned(ctx, detailInput{actor: in.actor, id: result.String("id")})
	}
}

func authorizeMemberSave(ctx context.Context, tx memberTx, in memberSaveInput) (memberSavePlan, error) {
	if in.actor == "" {
		return memberSavePlan{}, resource.NotFound
	}
	if user, ok := identity.UserFromContext(ctx); ok && user.ID != in.actor {
		return memberSavePlan{}, resource.NotFound
	}
	if principal, ok := identity.PrincipalFromContext(ctx); ok && principal.UserID != in.actor {
		return memberSavePlan{}, resource.NotFound
	}
	// 先持有审批所有者锁，再锁资源和账号。
	save, err := tx.BeginSave(ctx, in.actor, in.id)
	if err != nil {
		return memberSavePlan{}, err
	}
	return prepareMemberSave(ctx, tx, in, save)
}

func (s *Service) PublishDraft(ctx context.Context, tx pgx.Tx, a resource.Approval, payload resource.Object) error {
	if a.Kind != "kb" || a.ResourceID == "" || a.RequesterID == "" || (a.Action != "create" && a.Action != "update") {
		return resource.NotFound
	}
	save := resource.ContentSave{ID: a.ResourceID, Create: a.Action == "create", Draft: maps.Clone(payload)}
	// 审批调用方已锁定所有者；只在传入的事务中发布和审计。
	bound := &memberChangeTx{change{tx: tx}}
	in := memberSaveInput{actor: a.RequesterID, id: a.ResourceID, match: payload.String("_match")}
	plan, err := prepareMemberSave(ctx, bound, in, save)
	if err != nil {
		return err
	}
	if err = writeMemberSave(ctx, plan, in); err != nil {
		return err
	}
	_, err = bound.Audit(ctx, "save")
	return err
}

func prepareMemberSave(ctx context.Context, tx memberTx, in memberSaveInput, save resource.ContentSave) (memberSavePlan, error) {
	target, err := tx.LockContent(ctx, in.actor, save.ID, save.Create)
	if err != nil {
		return memberSavePlan{}, err
	}
	current := target.Current
	var old resource.Object
	if !save.Create {
		if !ownedBy(current.KnowledgeBase, in.actor) {
			return memberSavePlan{}, resource.NotFound
		}
		if err := tx.RequireEditable(ctx); err != nil {
			return memberSavePlan{}, err
		}
		if in.match == "" {
			return memberSavePlan{}, resource.Reject(428, "precondition_required", "更新需要 If-Match")
		}
		if in.match != fmt.Sprintf(`"%d"`, current.Revision) {
			return memberSavePlan{}, resource.Conflict
		}
		old, err = resourceObject(current, nil)
		if err != nil {
			return memberSavePlan{}, err
		}
	}
	fields, err := memberFields(ctx, in.fields, save.Draft, old)
	if err != nil {
		return memberSavePlan{}, err
	}
	plan := memberSavePlan{id: target.ID(), create: save.Create}
	if save.Review {
		// 草稿保留提交时的字段存在性，不固化后端选择的模型和默认配置。
		plan.draft = maps.Clone(fields)
		plan.draft["_match"] = in.match
		packAvatarDraft(fields, plan.draft)
	}
	writer := target
	if err := validateSave(ctx, writer, fields, old); err != nil {
		return memberSavePlan{}, err
	}
	if save.Review {
		plan.summary = resource.ReviewSummary(old, fields)
		return plan, nil
	}
	fields["enabled"] = save.Create || current.Enabled
	plan.writer, plan.fields, plan.tags = writer, fields, tx
	plan.patch, err = resourcePatch(fields)
	return plan, err
}

func memberFields(ctx context.Context, in, draft, old resource.Object) (resource.Object, error) {
	if draft != nil {
		if err := unpackAvatarDraft(ctx, draft); err != nil {
			return nil, err
		}
	}
	fields := resource.Object{}
	for _, key := range editableFields() {
		if v, ok := in[key]; ok {
			fields[key] = v
		} else if v, ok := draft[key]; ok {
			fields[key] = v
		}
	}
	for _, key := range []string{"name", "description"} {
		if _, ok := fields[key]; !ok && old != nil {
			fields[key] = old[key]
		}
	}
	name, err := saveName(fields.String("name"))
	if err != nil {
		return nil, err
	}
	fields["name"] = name
	if avatar, ok := fields[avatarChangeKey].(*avatarChange); ok {
		avatar.old = old.String("avatar_s3_key")
	}
	return fields, nil
}

func writeMemberSave(ctx context.Context, plan memberSavePlan, _ memberSaveInput) error {
	if plan.draft != nil {
		return nil
	}
	if err := plan.writer.Save(ctx, plan.patch); err != nil {
		return err
	}
	return saveAvatarAndTags(ctx, plan.writer, plan.tags, plan.fields)
}

func finishMemberSave(ctx context.Context, tx memberTx, plan memberSavePlan) (resource.Object, error) {
	if plan.draft != nil {
		action := "update"
		if plan.create {
			action = "create"
		}
		return tx.QueueDraft(ctx, action, plan.summary, plan.draft)
	}
	if _, err := tx.Audit(ctx, "save"); err != nil {
		return nil, err
	}
	if err := tx.ClearDraft(ctx); err != nil {
		return nil, err
	}
	return resource.Object{"id": plan.id}, nil
}
