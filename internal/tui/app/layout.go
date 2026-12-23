package app

// panel identifies one of the three columns, left to right.
type panel int

const (
	sidebar panel = iota
	mainPanel
	details
	panelCount
)

const (
	minWidth, minHeight = 40, 12
	twoColumnWidth      = 72
	threeColumnWidth    = 110
	sidebarWidth        = 28
	detailsWidth        = 36
	statusHeight        = 1
)

type rect struct{ x, y, w, h int }

func (r rect) contains(x, y int) bool {
	return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h
}

// layout holds each panel's rectangle; hidden panels have zero width.
type layout [panelCount]rect

func (l layout) visible(p panel) bool { return l[p].w > 0 }

// computeLayout fits the panels to the terminal. A wide terminal shows every
// open panel, a medium one the sidebar plus one other, a narrow one only the
// focused panel. The focused panel is therefore always visible.
func computeLayout(width, height int, open [panelCount]bool, focus panel) layout {
	var l layout
	show := [panelCount]bool{mainPanel: true}
	switch {
	case width >= threeColumnWidth:
		show = open
	case width >= twoColumnWidth:
		show[sidebar] = open[sidebar]
		show[details] = focus == details
		show[mainPanel] = focus != details
	default:
		show[mainPanel] = false
		show[focus] = true
	}
	h := height - statusHeight
	left, right := 0, width
	if width >= twoColumnWidth {
		if show[sidebar] {
			l[sidebar] = rect{0, 0, sidebarWidth, h}
			left = sidebarWidth
		}
		if show[details] && show[mainPanel] {
			right = width - detailsWidth
			l[details] = rect{right, 0, detailsWidth, h}
			show[details] = false
		}
		show[sidebar] = false
	}
	for p, s := range show { // exactly one panel is left to take the rest
		if s {
			l[p] = rect{left, 0, right - left, h}
		}
	}
	return l
}
