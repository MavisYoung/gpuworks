package app

// The cards workspaces hold are the platform's, as an instance's are: package
// workspaces says which (Manager.Cards) and the card occupancy asks it beside
// the engine, so their processes are never reported as somebody else's and
// the runtime check never runs on a card one of them uses.

// workspaceCardsReader returns the cards workspaces hold: identities, and
// device indexes for those whose cards came without one.
type workspaceCardsReader func() (idents []string, indexes []int)

func (o *cardOccupancy) setWorkspaceCards(read workspaceCardsReader) {
	o.workspaceCards.Store(&read)
}

// heldByWorkspaces is what the workspaces hold now; nothing on a node without
// them.
func (o *cardOccupancy) heldByWorkspaces() ([]string, []int) {
	if read := o.workspaceCards.Load(); read != nil {
		return (*read)()
	}
	return nil, nil
}
