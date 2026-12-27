package tui

// The help page lists the commands with what they take, and the keys.

func (m *model) drawHelp(c *canvas, bottom int) {
	th, t := m.th, m.t
	y := m.drawPageBand(c, t.pageTitles[pageHelp], "") + 1
	end := m.right()
	var rows []func(y int)
	heading := func(title string) {
		rows = append(rows, func(y int) { m.heading(c, y, title, end) })
	}
	nameW := 0
	for _, cmd := range commands {
		nameW = max(nameW, width(cmd.name)+1)
	}
	argsW := 0
	for _, cmd := range commands {
		argsW = max(argsW, width(t.argsText(cmd)))
	}
	heading(t.commandsTitle)
	for _, cmd := range commands {
		rows = append(rows, func(y int) {
			x := c.text(margin+2, y, pad("/"+cmd.name, nameW), ink(th.gold))
			x = c.text(x+2, y, pad(t.argsText(cmd), argsW), ink(th.ink3))
			c.fit(x+3, y, end-x-3, t.commandDesc[cmd.name], ink(th.ink))
		})
	}
	rows = append(rows, func(int) {})
	heading(t.keysTitle)
	keyW := 0
	for _, k := range t.keys {
		keyW = max(keyW, width(k[0]))
	}
	for _, k := range t.keys {
		rows = append(rows, func(y int) {
			x := c.text(margin+2, y, pad(k[0], keyW), ink(th.ink2))
			c.fit(x+3, y, end-x-3, k[1], ink(th.ink))
		})
	}
	room := bottom - 1 - y
	m.helpTop = max(0, min(m.helpTop, len(rows)-room))
	for i := m.helpTop; i < len(rows) && i-m.helpTop < room; i++ {
		rows[i](y + i - m.helpTop)
	}
	m.scrollMarks(c, y, room, m.helpTop, len(rows))
}
