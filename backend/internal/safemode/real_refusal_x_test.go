package safemode_test

import (
	"errors"

	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
)

// The tests' real refuse-to-start error comes from the restore's swap itself (restoreswap), which imports safemode:
// only a test outside the package may import it, so it hands the swap to the package's own tests here.
func init() {
	safemode.RealRefusal = func(dbPath string) error {
		_, err := restoreswap.RecoverAndApplyRestoreWith(dbPath, func(string) error {
			return errors.New("the staged file's check ran, which no refusal before it reaches")
		})
		return err
	}
}
