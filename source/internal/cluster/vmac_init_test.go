package cluster

import (
	"cfgdir/internal/core"
)

func init() { core.VmacAutoOff.Store(true) }
