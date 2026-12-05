package grpc

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/gamification/application/service"
	pb "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/gamification/v1/message"
)

func (h *Handler) WithShop(shop *service.Shop) *Handler {
	h.shop = shop
	return h
}

func (h *Handler) GetShop(ctx context.Context, _ *pb.GetShopRequest) (*pb.GetShopResponse, error) {
	id, err := h.shopUser(ctx)
	if err != nil {
		return nil, err
	}
	items, account, balance, err := h.shop.Get(ctx, id)
	if err != nil {
		return nil, mapShopError(err)
	}
	res := &pb.GetShopResponse{Balance: balance, Appearance: appearance(account)}
	for _, item := range items {
		reward := pb.ShopReward_SHOP_REWARD_STREAK_FREEZE
		if item.Frame != "" {
			reward = pb.ShopReward_SHOP_REWARD_AVATAR_FRAME
		}
		res.Items = append(res.Items, &pb.ShopItem{
			Sku: item.SKU, Reward: reward, Price: item.Price, FrameKey: item.Frame, Owned: item.Owned,
		})
	}
	return res, nil
}

func (h *Handler) RedeemShopItem(ctx context.Context, req *pb.RedeemShopItemRequest) (*pb.RedeemShopItemResponse, error) {
	id, err := h.shopUser(ctx)
	if err != nil {
		return nil, err
	}
	key, err := uuid.Parse(req.GetIdempotencyKey())
	if err != nil || key == uuid.Nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "invalid request key")
	}
	receipt, err := h.shop.Redeem(ctx, id, req.GetSku(), key.String(), req.GetExpectedPrice())
	if err != nil {
		return nil, mapShopError(err)
	}
	return &pb.RedeemShopItemResponse{TransactionId: receipt}, nil
}

func (h *Handler) SetAvatarFrame(ctx context.Context, req *pb.SetAvatarFrameRequest) (*pb.SetAvatarFrameResponse, error) {
	id, err := h.shopUser(ctx)
	if err != nil {
		return nil, err
	}
	account, err := h.shop.SetFrame(ctx, id, req.GetFrameKey())
	if err != nil {
		return nil, mapShopError(err)
	}
	return &pb.SetAvatarFrameResponse{Appearance: appearance(account)}, nil
}

func (h *Handler) BatchGetAvatarAppearances(
	ctx context.Context,
	req *pb.BatchGetAvatarAppearancesRequest,
) (*pb.BatchGetAvatarAppearancesResponse, error) {
	if _, err := h.shopUser(ctx); err != nil {
		return nil, err
	}
	if len(req.GetUserIds()) > 100 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "at most 100 user ids")
	}
	ids := make([]string, 0, len(req.GetUserIds()))
	for _, id := range req.GetUserIds() {
		value, err := uuid.Parse(id)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, "invalid user id")
		}
		ids = append(ids, value.String())
	}
	accounts, err := h.shop.Appearances(ctx, ids)
	if err != nil {
		return nil, mapShopError(err)
	}
	res := &pb.BatchGetAvatarAppearancesResponse{}
	for _, account := range accounts {
		res.Appearances = append(res.Appearances, appearance(account))
	}
	return res, nil
}

func (h *Handler) shopUser(ctx context.Context) (string, error) {
	id, err := getUserIDFromContext(ctx)
	if err != nil {
		return "", err
	}
	if h.shop == nil {
		return "", connect.NewError(connect.CodeUnavailable, "shop is unavailable")
	}
	return id, nil
}

func appearance(account service.ShopAccount) *pb.AvatarAppearance {
	return &pb.AvatarAppearance{UserId: account.UserID, FrameKey: account.ActiveFrame, Revision: account.Revision}
}

func mapShopError(err error) error {
	switch {
	case errors.Is(err, service.ErrShopItem):
		return connect.NewError(connect.CodeNotFound, err.Error())
	case errors.Is(err, service.ErrShopPrice), errors.Is(err, service.ErrShopOwned),
		errors.Is(err, service.ErrFrameNotOwned):
		return connect.NewError(connect.CodeFailedPrecondition, err.Error())
	case errors.Is(err, service.ErrShopReplay):
		return connect.NewError(connect.CodeAlreadyExists, err.Error())
	default:
		mapped := mapWalletDomainError(err)
		if connect.CodeOf(mapped) == connect.CodeInternal {
			return connect.NewError(connect.CodeInternal, "shop operation failed")
		}
		return mapped
	}
}
