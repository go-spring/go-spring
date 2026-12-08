/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package hclogadapter

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/hashicorp/go-hclog"

	"go-spring.org/log"
)

// appendFields converts hclog's alternating key/value args into gs fields and
// appends them to out, keeping hclog's conventions: non-string keys are
// stringified, an odd trailing value lands under hclog.MissingKey, and special
// value types render the way hclog renders them. Appending into the caller's
// slice lets one record build all of its fields with a single allocation.
func appendFields(out []log.Field, args []any) []log.Field {
	i := 0
	for ; i+1 < len(args); i += 2 {
		out = appendValue(out, keyString(args[i]), args[i+1])
	}
	if i < len(args) {
		if cs, ok := args[i].(hclog.CapturedStacktrace); ok {
			out = append(out, log.String("stacktrace", string(cs)))
		} else {
			out = appendValue(out, hclog.MissingKey, args[i])
		}
	}
	return out
}

// mergeArgs mirrors hclog's With: later keys win, keys are sorted, and an odd
// trailing value is appended under hclog.MissingKey after the sorted keys —
// the same position hclog uses.
func mergeArgs(implied, args []any) []any {
	vals := make(map[string]any, len(implied)/2+len(args)/2+1)
	for i := 0; i+1 < len(implied); i += 2 {
		vals[keyString(implied[i])] = implied[i+1]
	}
	for i := 0; i+1 < len(args); i += 2 {
		vals[keyString(args[i])] = args[i+1]
	}

	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	out := make([]any, 0, len(vals)*2+2)
	for _, k := range keys {
		out = append(out, k, vals[k])
	}
	if len(args)%2 == 1 {
		out = append(out, hclog.MissingKey, args[len(args)-1])
	}
	return out
}

// keyString mirrors hclog's key conversion, including its use of %s for
// non-string keys.
func keyString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%s", v)
}

func appendValue(out []log.Field, key string, v any) []log.Field {
	switch val := v.(type) {
	case error:
		if key == "error" {
			return append(out, log.Err(val))
		}
		return append(out, log.String(key, val.Error()))
	case time.Duration:
		return append(out, log.String(key, val.String()))
	case time.Time:
		return append(out, log.String(key, val.Format(time.RFC3339Nano)))
	case hclog.Format:
		if len(val) > 0 {
			if format, ok := val[0].(string); ok {
				return append(out, log.String(key, fmt.Sprintf(format, val[1:]...)))
			}
		}
		return append(out, log.Any(key, val))
	case hclog.Hex:
		return append(out, log.String(key, "0x"+strconv.FormatUint(uint64(val), 16)))
	case hclog.Octal:
		return append(out, log.String(key, "0"+strconv.FormatUint(uint64(val), 8)))
	case hclog.Binary:
		return append(out, log.String(key, "0b"+strconv.FormatUint(uint64(val), 2)))
	case hclog.Quote:
		return append(out, log.String(key, strconv.Quote(string(val))))
	case hclog.CapturedStacktrace:
		return append(out, log.String("stacktrace", string(val)))
	default:
		return append(out, log.Any(key, val))
	}
}
