package maingame

type Response struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	State *State `json:"state"`
}

func (g *Game) Status() Response {
	state := g.Snapshot()
	return Response{OK: true, State: &state}
}

func (g *Game) Execute(text string) Response {
	command, err := ParseCommand(text)
	if err == nil {
		err = g.Apply(command)
	}
	response := g.Status()
	if err != nil {
		response.OK = false
		response.Error = err.Error()
	}
	return response
}
