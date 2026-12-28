package wencai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
	"github.com/fireinrain/oneday-go/backend/internal/shared/timeutil"
	"github.com/fireinrain/oneday-go/backend/internal/store"
)

const (
	// MaxFavoritesPerUser 是单个用户最多收藏的问句数量。
	MaxFavoritesPerUser = 200
	// MaxSubscriptionsPerUser 是单个用户最多创建的策略订阅数量。
	MaxSubscriptionsPerUser = 50
)

// Favorite 是收藏问句的对外视图。
type Favorite struct {
	ID        int64  `json:"id"`
	Question  string `json:"question"`
	QueryType string `json:"query_type"`
	Note      string `json:"note,omitempty"`
	CreatedAt string `json:"created_at"`
}

// FavoriteInput 是新增收藏的入参。
type FavoriteInput struct {
	Question  string `json:"question"`
	QueryType string `json:"query_type,omitempty"`
	Note      string `json:"note,omitempty"`
}

func questionHash(question, queryType string) string {
	sum := sha256.Sum256([]byte(question + "\x00" + queryType))
	return hex.EncodeToString(sum[:])
}

// normalizeQuestion 使用查询入参的同一套归一化与校验规则（去控制字符、折叠空白、长度限制）。
func normalizeQuestion(question, queryType string) (QueryRequest, error) {
	return normalizeRequest(QueryRequest{Question: question, QueryType: queryType, Page: 1, PerPage: 1})
}

func favoriteView(f store.WencaiFavorite) Favorite {
	return Favorite{ID: f.ID, Question: f.Question, QueryType: f.QueryType, Note: f.Note, CreatedAt: f.CreatedAt}
}

func (s *Service) requireStore() error {
	if s == nil || s.store == nil {
		return apperr.Unavailable("问财收藏与订阅存储未配置")
	}
	return nil
}

// ListFavorites 返回当前用户的收藏问句。
func (s *Service) ListFavorites(ctx context.Context, userID int64) ([]Favorite, error) {
	if err := s.requireStore(); err != nil {
		return nil, err
	}
	rows, err := s.store.ListWencaiFavorites(ctx, userID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	out := make([]Favorite, 0, len(rows))
	for _, r := range rows {
		// 历史存量收藏若包含北交所/北证/新三板问句，直接隐藏不再展示。
		if isExcludedQuestion(r.Question) {
			continue
		}
		out = append(out, favoriteView(r))
	}
	return out, nil
}

// AddFavorite 收藏一个问句（同一用户同一问句幂等返回原记录）。
func (s *Service) AddFavorite(ctx context.Context, userID int64, in FavoriteInput) (Favorite, error) {
	if err := s.requireStore(); err != nil {
		return Favorite{}, err
	}
	req, err := normalizeQuestion(in.Question, in.QueryType)
	if err != nil {
		return Favorite{}, err
	}
	hash := questionHash(req.Question, req.QueryType)
	existing, err := s.store.GetWencaiFavoriteByHash(ctx, userID, hash)
	if err != nil {
		return Favorite{}, apperr.Internal(err)
	}
	if existing != nil {
		return favoriteView(*existing), nil
	}
	all, err := s.store.ListWencaiFavorites(ctx, userID)
	if err != nil {
		return Favorite{}, apperr.Internal(err)
	}
	if len(all) >= MaxFavoritesPerUser {
		return Favorite{}, apperr.Validation(fmt.Sprintf("收藏数量已达上限（%d 条），请先清理部分收藏", MaxFavoritesPerUser))
	}
	note := strings.TrimSpace(in.Note)
	if len([]rune(note)) > 100 {
		return Favorite{}, apperr.Validation("备注过长，请控制在 100 字以内")
	}
	saved, err := s.store.AddWencaiFavorite(ctx, userID, req.Question, req.QueryType, hash, note)
	if err != nil {
		return Favorite{}, apperr.Internal(err)
	}
	return favoriteView(saved), nil
}

// DeleteFavorite 删除当前用户的一条收藏。
func (s *Service) DeleteFavorite(ctx context.Context, userID, id int64) error {
	if err := s.requireStore(); err != nil {
		return err
	}
	if id <= 0 {
		return apperr.Validation("收藏 ID 无效")
	}
	ok, err := s.store.DeleteWencaiFavorite(ctx, userID, id)
	if err != nil {
		return apperr.Internal(err)
	}
	if !ok {
		return apperr.NotFound("收藏不存在或已被删除")
	}
	return nil
}

// nowText 返回当前东八区时间字符串。
func (s *Service) nowText() string {
	return s.now().In(timeutil.CN).Format(timeutil.DateTimeLayout)
}
