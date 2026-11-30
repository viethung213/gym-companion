package command

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/social/application/port"
	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
	"github.com/viethung213/gym-companion/internal/social/domain/event"
	"github.com/viethung213/gym-companion/internal/social/domain/repository"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

// BrandRole is the role of approved brand partners, the only ones who advertise.
const BrandRole = "brand"

// SponsoredPostInput is what a partner writes for an ad.
type SponsoredPostInput struct {
	Title         string
	CoverImageURL string
	CTALabel      string
	CTAURL        string
	Description   string
	PromoCode     string
	EndsAt        *time.Time
}

func (in *SponsoredPostInput) content(now time.Time) (*vo.SponsoredContent, error) {
	return vo.NewSponsoredContent(in.Title, in.CoverImageURL, in.CTALabel, in.CTAURL,
		in.Description, in.PromoCode, in.EndsAt, now)
}

// brand returns the author's snapshot when the author is a brand partner.
func brand(ctx context.Context, users repository.UserSnapshotRepository, userID string) (name, avatar string, err error) {
	u, err := users.GetByID(ctx, userID)
	if err != nil {
		return "", "", fmt.Errorf("read author: %w", err)
	}
	if u == nil || u.Role() != BrandRole {
		return "", "", derror.ErrUnauthorized
	}
	return u.FullName(), u.AvatarURL(), nil
}

// CreateSponsoredPostHandler publishes a partner's ad and announces it to every user.
type CreateSponsoredPostHandler struct {
	repo   repository.SponsoredPostRepository
	users  repository.UserSnapshotRepository
	events port.EventRecorder
	tx     port.TransactionManager
	now    func() time.Time
}

func NewCreateSponsoredPostHandler(
	repo repository.SponsoredPostRepository, users repository.UserSnapshotRepository,
	events port.EventRecorder, tx port.TransactionManager, now func() time.Time,
) *CreateSponsoredPostHandler {
	return &CreateSponsoredPostHandler{repo: repo, users: users, events: events, tx: tx, now: now}
}

func (h *CreateSponsoredPostHandler) Handle(ctx context.Context, userID string, in *SponsoredPostInput) (*CreatePostResult, error) {
	name, avatar, err := brand(ctx, h.users, userID)
	if err != nil {
		return nil, err
	}
	now := h.now().UTC()
	content, err := in.content(now)
	if err != nil {
		return nil, err
	}
	item, err := aggregate.NewSponsoredItem(uuid.NewString(), userID, content, now)
	if err != nil {
		return nil, err
	}
	err = h.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		if saveErr := h.repo.Create(txCtx, item); saveErr != nil {
			return fmt.Errorf("save sponsored post: %w", saveErr)
		}
		return h.events.RecordEvents(txCtx, []any{&event.SponsoredPostPublishedEvent{
			PostID: item.ID(), BrandID: userID, BrandName: name, Title: content.Title(), CreatedAt: now,
		}})
	})
	if err != nil {
		return nil, err
	}
	return &CreatePostResult{Item: item, UserName: name, UserAvatarURL: avatar}, nil
}

// authorsAd loads an ad its author may change.
func authorsAd(ctx context.Context, repo repository.SponsoredPostRepository, userID, id string) (*aggregate.FeedItem, error) {
	item, err := repo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("read sponsored post: %w", err)
	}
	if item == nil || item.ItemType() != vo.ItemTypeSponsored {
		return nil, derror.ErrPostNotFound
	}
	if item.UserID() != userID {
		return nil, derror.ErrUnauthorized
	}
	return item, nil
}

// UpdateSponsoredPostHandler edits an ad; edits announce nothing.
type UpdateSponsoredPostHandler struct {
	repo  repository.SponsoredPostRepository
	users repository.UserSnapshotRepository
	tx    port.TransactionManager
	now   func() time.Time
}

func NewUpdateSponsoredPostHandler(
	repo repository.SponsoredPostRepository, users repository.UserSnapshotRepository,
	tx port.TransactionManager, now func() time.Time,
) *UpdateSponsoredPostHandler {
	return &UpdateSponsoredPostHandler{repo: repo, users: users, tx: tx, now: now}
}

func (h *UpdateSponsoredPostHandler) Handle(ctx context.Context, userID, id string, in *SponsoredPostInput) (*CreatePostResult, error) {
	name, avatar, err := brand(ctx, h.users, userID)
	if err != nil {
		return nil, err
	}
	now := h.now().UTC()
	content, err := in.content(now)
	if err != nil {
		return nil, err
	}
	var item *aggregate.FeedItem
	err = h.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		ad, findErr := authorsAd(txCtx, h.repo, userID, id)
		if findErr != nil {
			return findErr
		}
		if updErr := ad.UpdateSponsored(content, now); updErr != nil {
			return updErr
		}
		item = ad
		return h.repo.Update(txCtx, ad)
	})
	if err != nil {
		return nil, err
	}
	return &CreatePostResult{Item: item, UserName: name, UserAvatarURL: avatar}, nil
}

// EndSponsoredPostHandler stops an ad from showing in feeds.
type EndSponsoredPostHandler struct {
	repo  repository.SponsoredPostRepository
	users repository.UserSnapshotRepository
	tx    port.TransactionManager
	now   func() time.Time
}

func NewEndSponsoredPostHandler(
	repo repository.SponsoredPostRepository, users repository.UserSnapshotRepository,
	tx port.TransactionManager, now func() time.Time,
) *EndSponsoredPostHandler {
	return &EndSponsoredPostHandler{repo: repo, users: users, tx: tx, now: now}
}

func (h *EndSponsoredPostHandler) Handle(ctx context.Context, userID, id string) (*CreatePostResult, error) {
	var item *aggregate.FeedItem
	err := h.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		ad, findErr := authorsAd(txCtx, h.repo, userID, id)
		if findErr != nil {
			return findErr
		}
		if endErr := ad.EndSponsored(h.now()); endErr != nil {
			return endErr
		}
		item = ad
		return h.repo.Update(txCtx, ad)
	})
	if err != nil {
		return nil, err
	}
	res := &CreatePostResult{Item: item}
	if u, err := h.users.GetByID(ctx, userID); err == nil && u != nil {
		res.UserName, res.UserAvatarURL = u.FullName(), u.AvatarURL()
	}
	return res, nil
}
