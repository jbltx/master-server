//go:build !nomongo

package cmd

import _ "github.com/jbltx/master-server/store/mongo" // registers the mongo driver
