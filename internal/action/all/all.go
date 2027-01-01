// Package all links every kind of built-in action into the spot binary (#36):
// a kind registers its actions from a package of its own, and is known only
// where that package is linked. The binary imports this package, so a config
// that names an action is checked, and done, against all of them; nothing else
// needs to know which kinds there are.
//
// A new kind adds its package here, as a blank import:
//
//	import _ "github.com/KopyTKG/spot/internal/action/<kind>"
package all

import (
	_ "github.com/KopyTKG/spot/internal/action/hyprland"
	_ "github.com/KopyTKG/spot/internal/action/root"
	_ "github.com/KopyTKG/spot/internal/action/system"
	_ "github.com/KopyTKG/spot/internal/action/themes"
)
