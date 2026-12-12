package main

import "github.com/charmbracelet/lipgloss"

var (
	cBg      = lipgloss.Color("#14121C")
	cPanel   = lipgloss.Color("#1C1928")
	cBorder  = lipgloss.Color("#3A3450")
	cAccent  = lipgloss.Color("#C084FC")
	cAccent2 = lipgloss.Color("#67E8F9")
	cText    = lipgloss.Color("#E7E3F4")
	cMuted   = lipgloss.Color("#8A84A3")
	cDim     = lipgloss.Color("#5B5672")
	cSel     = lipgloss.Color("#2E2742")
	cOK      = lipgloss.Color("#4ADE80")
	cWarn    = lipgloss.Color("#FBBF24")
	cErr     = lipgloss.Color("#F87171")

	sLogo = lipgloss.NewStyle().Foreground(cAccent).Bold(true)
	sTab  = lipgloss.NewStyle().Foreground(cMuted).Padding(0, 2)
	sTabOn = lipgloss.NewStyle().Foreground(cBg).Background(cAccent).Bold(true).Padding(0, 2)
	sMuted = lipgloss.NewStyle().Foreground(cMuted)
	sDim   = lipgloss.NewStyle().Foreground(cDim)
	sText  = lipgloss.NewStyle().Foreground(cText)
	sBold  = lipgloss.NewStyle().Foreground(cText).Bold(true)
	sKey   = lipgloss.NewStyle().Foreground(cAccent2).Bold(true)
	sOK    = lipgloss.NewStyle().Foreground(cOK)
	sWarn  = lipgloss.NewStyle().Foreground(cWarn)
	sErr   = lipgloss.NewStyle().Foreground(cErr)

	sPanel = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cBorder).Padding(0, 1)
	sPanelFocus = sPanel.BorderForeground(cAccent)
	sCode  = lipgloss.NewStyle().Foreground(cAccent2).Background(cPanel).Padding(0, 1)
	sChip  = lipgloss.NewStyle().Foreground(cText).Background(cSel).Padding(0, 1)
	sLabel = lipgloss.NewStyle().Foreground(cMuted).Width(11)
)

func toolStyle(id string) lipgloss.Style {
	if t := toolByID(id); t != nil {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(t.Color))
	}
	return sText
}
