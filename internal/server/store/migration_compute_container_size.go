package store

import "gorm.io/gorm"

// addComputeContainerSize adds the CPU and memory a compute container's start
// asked for; 0 is the site's own size.
func addComputeContainerSize(db *gorm.DB) error {
	for _, column := range []string{"want_cpu_millis", "want_memory_bytes"} {
		if db.Migrator().HasColumn("compute_containers", column) {
			continue
		}
		if err := db.Exec("ALTER TABLE `compute_containers` ADD COLUMN `" + column + "` integer NOT NULL DEFAULT 0").Error; err != nil {
			return err
		}
	}
	return nil
}
