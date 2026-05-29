/*
 * Teleport
 * Copyright (C) 2026 Gravitational, Inc.
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program.  If not, see <http://www.gnu.org/licenses/>.
 */

package azure

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/arm"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/resourcegraph/armresourcegraph"
	"github.com/gravitational/teleport"
	"github.com/gravitational/trace"
)

// ResourceGraphClient is a client for Azure Resource Graph (ARG) VM discovery.
type ResourceGraphClient interface {
	// QueryLinuxVMs returns running Linux VMs matching the supplied scope and filters.
	QueryLinuxVMs(ctx context.Context, params QueryLinuxVMsParams) ([]*VirtualMachine, error)
}

// argResourcesAPI is the slice of armresourcegraph.Client we depend on, extracted as an interface
// so unit tests can fake the SDK without spinning up a real ARG client.
type argResourcesAPI interface {
	Resources(ctx context.Context, query armresourcegraph.QueryRequest, options *armresourcegraph.ClientResourcesOptions) (armresourcegraph.ClientResourcesResponse, error)
}

type resourceGraphClient struct {
	logger       *slog.Logger
	resourcesAPI argResourcesAPI
}

// NewResourceGraphClient returns a ResourceGraphClient backed by the official
// Azure SDK's armresourcegraph.Client.
func NewResourceGraphClient(cred azcore.TokenCredential, options *arm.ClientOptions) (ResourceGraphClient, error) {
	client, err := armresourcegraph.NewClient(cred, options)
	if err != nil {
		return nil, trace.Wrap(err)
	}

	return &resourceGraphClient{
		logger:       slog.Default().With(teleport.ComponentKey, "azure_resource_graph_client"),
		resourcesAPI: client,
	}, nil
}

// argPageSize is the per-page row limit passed to Resource Graph as QueryRequestOptions.Top.
// The SDK names the field "Top" after the underlying REST parameter; we alias it here to make
// the call site read as a page size and to give argMaxPagesPerChunk a real symbol to reference.
const argPageSize int32 = 1_000

// argResourceGraphResultMaxPages bounds the SkipToken pagination loop in a single chunk's worth of Resource Graph results.
// QueryVMs asks for argPageSize rows per page, so this allows up to argPageSize x argResourceGraphResultMaxPages rows
// (about one million) per chunk before treating pagination as runaway.
//
// Source: https://learn.microsoft.com/en-us/azure/governance/resource-graph/concepts/guidance-for-throttled-requests#pagination
const argResourceGraphResultMaxPages = 1_000

// getString returns a required string field from an ARG row.
func getRequiredARGString(m map[string]any, key string) (string, error) {
	v, ok := m[key]
	if !ok || v == nil {
		return "", trace.BadParameter("required field %q is missing", key)
	}

	s, ok := v.(string)
	if !ok {
		return "", trace.BadParameter("field %q has unexpected type %T (expected string)", key, v)
	}

	if s == "" {
		return "", trace.BadParameter("required field %q is empty", key)
	}

	return s, nil
}

// getStringMap extracts a map[string]string from an ARG row's nested object
// field. It is best-effort: malformed shape (missing, nil, or wrong-type outer;
// nil or non-string inner values) is logged at debug and the affected entries
// are dropped, rather than failing the parent row.
//
// Non-string values are dropped, not stringified. The general rule is that
// callers may use tag values as inputs to identity, authorization, or selector
// logic, where a fmt.Sprint'd Go literal (e.g. "map[k:v]") could be
// misinterpreted as a value Azure actually returned. The live caller making
// this concrete today is lib/srv/server/azure_watcher.go, which feeds vm.Tags
// into services.MatchLabels for discovery label matching; dropping non-string
// values enforces "selectors only see literal string values Azure returned" so
// drifted ARG output cannot present unintended selector matches.
func getStringMap(ctx context.Context, log *slog.Logger, m map[string]any, key string) map[string]string {
	raw, ok := m[key]
	if !ok || raw == nil {
		return map[string]string{}
	}

	asMap, ok := raw.(map[string]any)
	if !ok {
		log.DebugContext(ctx, "Resource Graph row has malformed tags; using empty map",
			"key", key, "got_type", fmt.Sprintf("%T", raw))
		return map[string]string{}
	}

	out := make(map[string]string, len(asMap))
	for k, v := range asMap {
		if v == nil {
			continue
		}

		s, ok := v.(string)
		if !ok {
			log.DebugContext(ctx, "Dropping non-string Resource Graph tag value",
				"key", key, "tag_key", k, "got_type", fmt.Sprintf("%T", v))
			continue
		}

		out[k] = s
	}

	return out
}
