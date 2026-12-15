package cli

import (
	"github.com/spf13/cobra"

	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/report"
	"github.com/kanggu12/du-xt/internal/machine/accounts"
)

// newBy is `duxt by`.
func newBy(s streams) *cobra.Command {
	var o scanOptions
	var asJSON, asCSV bool
	c := &cobra.Command{
		Use:   "by owner|group [folder ...]",
		Short: "Show what each owner or group has in a folder",
		Long: `Show what each owner or group has in a folder, the most first.

A file with several names counts once, for its owner. The names of owners come
from /etc/passwd and /etc/group, and then from getent, which knows the users of
a directory such as LDAP; an owner without a name is shown by its number.`,
		Example: `  duxt by owner /home
  duxt by group -x --json /srv`,
	}
	f := c.Flags()
	f.SortFlags = false
	o.ownFlags(f)
	f.BoolVar(&asJSON, "json", false, "write JSON")
	f.BoolVar(&asCSV, "csv", false, "write CSV")
	c.RunE = func(c *cobra.Command, args []string) error {
		if len(args) == 0 || args[0] != "owner" && args[0] != "group" {
			return usagef("by takes owner or group, like duxt by owner /home")
		}
		group := args[0] == "group"
		if asJSON && asCSV {
			return usagef("only one of --json and --csv")
		}
		paths, err := given(args[1:])
		if err != nil {
			return err
		}
		if err := o.prepare(); err != nil {
			return err
		}
		if err := o.leftOut(paths); err != nil {
			return err
		}
		o.Owners = tree.ByUser
		if group {
			o.Owners = tree.ByGroup
		}
		out, flush := buffered(s)
		var rows report.OwnedCSV
		if asCSV {
			rows = report.NewOwnedCSV(out)
		}
		err = o.each(c.Context(), paths, s, func(r *scan.Result) {
			owned := &report.Owned{Result: r, Group: group, List: r.Tree.Owners()}
			ids := make([]uint32, len(owned.List))
			for i, w := range owned.List {
				ids[i] = w.ID
			}
			owned.Names = accounts.Names(ids, group)
			switch {
			case asJSON:
				report.OwnedJSON(out, owned)
			case asCSV:
				rows.Add(owned)
			default:
				report.OwnedTable{W: out, Width: s.outWidth, Rows: s.rows(8)}.Add(owned)
			}
		}, func(string, error) {})
		if ferr := flush(); ferr != nil {
			return ferr
		}
		return err
	}
	return c
}
