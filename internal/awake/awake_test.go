package awake

import "testing"

func TestKeeper(t *testing.T) {
	var k Keeper
	for _, on := range []bool{false, true, true, false, false, true, false} {
		k.Set(on)
		if (k.stop != nil) != on {
			t.Fatal(on)
		}
	}
}
