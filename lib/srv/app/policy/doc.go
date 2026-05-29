/*
 * Teleport
 * Copyright (C) 2026  Gravitational, Inc.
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

// Package policy implements per-request HTTP authorization for Teleport
// App Access, as specified in RFD 0303 (Policy-Based App Access).
//
// This file set is the pure, dependency-free foundation of the feature:
// wire-form request-path validation (see ValidateWireform) and
// path-pattern matching (see Compile and Matcher.Match). Neither piece
// touches HTTP, resources, or the backend, so both are exercised
// entirely by table-driven unit tests. Later layers add predicate
// evaluation, the decision engine, the dynamic resources, and the agent
// request handler that calls into them.
//
// Both pieces operate on the request path in the byte form Teleport
// forwards upstream: Go's r.URL.EscapedPath() (the percent-encoded
// path), with the query excluded. Matching is byte-literal and
// case-sensitive. Sourcing the path this way, rather than from the raw
// r.RequestURI, keeps the bytes the policy evaluates identical to the
// bytes the reverse proxy sends upstream, including for non-ASCII paths
// that Go re-encodes: a received /unié is forwarded, and matched, as
// /uni%C3%A9.
package policy
