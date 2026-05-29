// Teleport
// Copyright (C) 2025 Gravitational, Inc.
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <http://www.gnu.org/licenses/>.

package filters

import (
	"github.com/gravitational/trace"

	"github.com/gravitational/teleport/api/types"
	"github.com/gravitational/teleport/lib/utils"
)

type matcherFn[T any] func(T, Params[T]) bool

func newIDMatcher[T any](id string) matcherFn[T] {
	return func(item T, params Params[T]) bool {
		return params.GetID != nil && params.GetID(item) == id
	}
}

func newRegexNameMatcher[T any](nameRegex string) (matcherFn[T], error) {
	re, err := utils.CompileExpression(nameRegex)
	if err != nil {
		return nil, trace.Wrap(err)
	}
	return func(item T, params Params[T]) bool {
		return params.GetName != nil && re.MatchString(params.GetName(item))
	}, nil
}

// Filters is a set of subFilters that recognize which Identity Center resources
// to manage.
type Filters[T any] struct {
	include []matcherFn[T]
	exclude []matcherFn[T]
}

// Validate asserts the supplied collection protobuf `AWSICResourceFilter` objects
// represent a valid filter.
func Validate(inputFilters []*types.AWSICResourceFilter) error {
	_, err := New[any](inputFilters)
	return trace.Wrap(err)
}

// New compiles a new [Filters] instance from the supplied collection of
// [types.AWSICResourceFilter] objects.
func New[T any](inputFilters []*types.AWSICResourceFilter) (Filters[T], error) {
	var out Filters[T]

	for _, filter := range inputFilters {
		switch include := filter.Include.(type) {
		case *types.AWSICResourceFilter_NameRegex:
			matcher, err := newRegexNameMatcher[T](include.NameRegex)
			if err != nil {
				return Filters[T]{}, trace.Wrap(err)
			}
			out.include = append(out.include, matcher)

		case *types.AWSICResourceFilter_Id:
			out.include = append(out.include, newIDMatcher[T](include.Id))

		case nil:

		default:
			return Filters[T]{}, trace.BadParameter("unsupported include subfilter type: %T", include)
		}

		switch exclude := filter.Exclude.(type) {
		case *types.AWSICResourceFilter_ExcludeNameRegex:
			matcher, err := newRegexNameMatcher[T](exclude.ExcludeNameRegex)
			if err != nil {
				return Filters[T]{}, trace.Wrap(err)
			}
			out.exclude = append(out.exclude, matcher)

		case *types.AWSICResourceFilter_ExcludeId:
			out.exclude = append(out.exclude, newIDMatcher[T](exclude.ExcludeId))

		case nil:

		default:
			return Filters[T]{}, trace.BadParameter("unsupported exclude subfilter type: %T", exclude)
		}
	}

	return out, nil
}

// Params holds extractor functions for the given type
type Params[T any] struct {
	// GetName is a function that gets the name of an item.
	GetName func(T) string
	// GetID is a function that gets the ID of an item.
	GetID func(T) string
}

// Filter filters items based on the filters and parameters. Exclude filters are
// always applied first, regardless of the order the filters were defined in the
// plugin settings.
func (fs *Filters[T]) Filter(items []T, params Params[T]) []T {
	if len(fs.include) == 0 && len(fs.exclude) == 0 {
		return items
	}

	out := make([]T, 0, len(items))
	for _, item := range items {
		if fs.includeItem(item, params) {
			out = append(out, item)
		}
	}
	return out
}

func (fs *Filters[T]) includeItem(item T, params Params[T]) bool {
	for _, exclude := range fs.exclude {
		if exclude(item, params) {
			return false
		}
	}

	if len(fs.include) == 0 {
		return true
	}

	for _, include := range fs.include {
		if include(item, params) {
			return true
		}
	}
	return false
}
