package utils

import (
	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/errors"

	"github.com/gofiber/fiber/v3"
)

func TagExclusionFromQuery(c fiber.Ctx) (catalogv2.TagExclusion, *errors.AppError) {
	e, err := catalogv2.ParseTagExclusion(c.Query("exclude_tag_ids"), c.Query("exclude_tag_trees"))
	if err != nil {
		return catalogv2.TagExclusion{}, errors.ErrBadRequest("最多屏蔽 100 个标签")
	}
	return e, nil
}
