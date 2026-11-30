package grpc

import (
	socialv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/social/v1/message"
	"github.com/viethung213/gym-companion/internal/social/application/query"
)

// MapFeedItemDTOToProto exposes the feed item mapping to the black-box tests.
func MapFeedItemDTOToProto(item *query.FeedItemDTO) *socialv1message.FeedItem {
	return mapFeedItemDTOToProto(item)
}
