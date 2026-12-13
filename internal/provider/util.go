package provider

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/abtme/terraform-provider-porkbun/internal/client"
)

// clientFrom pulls the API client out of ProviderData. It returns nil (and
// no error) before the provider is configured.
func clientFrom(data any, diags *diag.Diagnostics) *client.Client {
	if data == nil {
		return nil
	}
	c, ok := data.(*client.Client)
	if !ok {
		diags.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T", data))
		return nil
	}
	return c
}

// baseResource holds the client for every resource and data source.
type baseResource struct {
	client *client.Client
}

func addWarnings(diags *diag.Diagnostics, what string, warns []string) {
	for _, w := range warns {
		diags.AddWarning("Porkbun: "+what, w)
	}
}

func setToStrings(ctx context.Context, s types.Set, diags *diag.Diagnostics) []string {
	if s.IsNull() || s.IsUnknown() {
		return nil
	}
	var out []string
	diags.Append(s.ElementsAs(ctx, &out, false)...)
	return out
}

func listToStrings(ctx context.Context, l types.List, diags *diag.Diagnostics) []string {
	if l.IsNull() || l.IsUnknown() {
		return nil
	}
	var out []string
	diags.Append(l.ElementsAs(ctx, &out, false)...)
	return out
}

func stringsToSet(vals []string) types.Set {
	elems := make([]attr.Value, 0, len(vals))
	for _, v := range vals {
		elems = append(elems, types.StringValue(v))
	}
	return types.SetValueMust(types.StringType, elems)
}

func stringsToList(vals []string) types.List {
	elems := make([]attr.Value, 0, len(vals))
	for _, v := range vals {
		elems = append(elems, types.StringValue(v))
	}
	return types.ListValueMust(types.StringType, elems)
}

func stringMap(m map[string]string) types.Map {
	elems := map[string]attr.Value{}
	for k, v := range m {
		elems[k] = types.StringValue(v)
	}
	return types.MapValueMust(types.StringType, elems)
}

// normName lowercases a host name and drops a trailing dot.
func normName(s string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
}

// sameNameSet reports whether two lists of host names hold the same names,
// ignoring case, order and trailing dots.
func sameNameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x := make([]string, len(a))
	y := make([]string, len(b))
	for i := range a {
		x[i] = normName(a[i])
		y[i] = normName(b[i])
	}
	sort.Strings(x)
	sort.Strings(y)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// splitID splits an import id "a/b" (or "a:b") into n parts.
func splitID(id string, n int, format string, diags *diag.Diagnostics) []string {
	sep := "/"
	if !strings.Contains(id, "/") && strings.Contains(id, ":") {
		sep = ":"
	}
	parts := strings.SplitN(id, sep, n)
	if len(parts) != n {
		diags.AddError("Invalid import id", fmt.Sprintf("Expected %s, got %q.", format, id))
		return nil
	}
	for _, p := range parts {
		if p == "" {
			diags.AddError("Invalid import id", fmt.Sprintf("Expected %s, got %q.", format, id))
			return nil
		}
	}
	return parts
}

// keepIfEqualFold keeps the prior value when the API returns the same text in
// another case, so server-side case changes do not show up as diffs.
func keepIfEqualFold(prior types.String, remote string) types.String {
	if !prior.IsNull() && !prior.IsUnknown() && strings.EqualFold(prior.ValueString(), remote) {
		return prior
	}
	return types.StringValue(remote)
}

type diagsT = diag.Diagnostics
