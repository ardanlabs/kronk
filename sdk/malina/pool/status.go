package pool

import "context"

// ModelStatus returns loaded and in-flight Malina models.
func (p *Pool) ModelStatus() ([]ModelDetail, error) {
	entries, loading, usage := p.engine.StatusSnapshot()
	reservedByKey := make(map[string]int64, len(usage.Reservations))
	for _, reservation := range usage.Reservations {
		reservedByKey[reservation.Key] = reservation.VRAMBytes + reservation.RAMBytes
	}

	details := make([]ModelDetail, 0, len(entries)+len(loading))

	for _, entry := range entries {
		handle := entry.Value
		details = append(details, ModelDetail{
			ID:                entry.Key,
			Backend:           "malina",
			ModelFamily:       entry.Key,
			Size:              p.modelSize(entry.Key),
			VRAMTotal:         reservedByKey[entry.Key],
			Slots:             handle.ModelConfig().Concurrency,
			ExpiresAt:         p.engine.EntryExpiresAt(entry),
			ActiveGenerations: handle.ActiveGenerations(),
			Status:            ModelStatusLoaded,
		})
	}

	for _, reservation := range loading {
		details = append(details, ModelDetail{
			ID:          reservation.Key,
			Backend:     "malina",
			ModelFamily: reservation.Key,
			Size:        p.modelSize(reservation.Key),
			VRAMTotal:   reservation.VRAMBytes + reservation.RAMBytes,
			Status:      ModelStatusLoading,
		})
	}

	return details, nil
}

func (p *Pool) modelSize(modelID string) int64 {
	size, err := p.loader.modelSize(modelID)
	if err != nil {
		p.loader.log(context.Background(), "malina-model-status",
			"status", "model-size-unavailable",
			"model-id", modelID,
			"ERROR", err,
		)
	}

	return size
}
