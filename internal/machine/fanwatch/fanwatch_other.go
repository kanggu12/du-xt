//go:build !linux

package fanwatch

import "errors"

// Watch follows the changes on one filesystem.
type Watch struct{}

// Start fails: there is no fanotify.
func Start(string) (*Watch, error) { return nil, errors.ErrUnsupported }

// Stop returns nothing.
func (*Watch) Stop() (map[string]*Change, bool) { return nil, false }
