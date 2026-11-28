package samplegame

// LegalCommands uses the sample's own validation to describe operations to clients.
func (g *Game) LegalCommands() []Command {
	if g.Over() {
		return nil
	}
	candidates := append(g.candidates(), Command{Kind: "end"})
	var result []Command
	seen := make(map[string]bool)
	for _, command := range candidates {
		copies := []Command{command}
		if command.Kind == "play" {
			key := g.Hand(g.Side())[command.Card].LocalizeTag()
			copies = nil
			for index, instance := range g.Hand(g.Side()) {
				if instance.LocalizeTag() == key {
					copy := command
					copy.Card = index
					copies = append(copies, copy)
				}
			}
		}
		for _, candidate := range copies {
			text := candidate.String()
			if !seen[text] && g.validate(candidate) == nil {
				seen[text] = true
				result = append(result, candidate)
			}
		}
	}
	return result
}
