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
	items, _, balance, err := h.shop.Get(ctx, id)
	if err != nil {
		return nil, mapShopError(err)
	}
	res := &pb.GetShopResponse{Balance: balance}
	for _, item := range items {
		res.Items = append(res.Items, &pb.ShopItem{
			Sku: item.SKU, Reward: pb.ShopReward_SHOP_REWARD_STREAK_FREEZE, Price: item.Price, Owned: item.Owned,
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

func mapShopError(err error) error {
	switch {
	case errors.Is(err, service.ErrShopItem):
		return connect.NewError(connect.CodeNotFound, err.Error())
	case errors.Is(err, service.ErrShopPrice), errors.Is(err, service.ErrShopOwned):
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
