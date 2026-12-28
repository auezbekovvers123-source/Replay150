# Replay150 Studio

Studio is a dark control panel for a game recorder, made of glass over soft colored light. It sits beside games, often at night.

- **Layers:** the backdrop is light. Glass panels hold controls. Lists and text fields are solid dark wells, because content must be easy to read. Never put glass on a list.
- **Glass:** `glass.go` draws it. Edges bend the backdrop, split it slightly and catch light from the top left. Keep a pane's center calm. Corners are rounded: 22px panels, full capsules for buttons, 10px fields.
- **Type:** Segoe UI, scaled with the display. 54px for buffered time, 26px for page titles, 16px for the rest. Semibold marks titles, the primary button and the current choice. Supporting text is muted, not smaller.
- **Color:** mint marks buffered footage, the one primary button on a page, switches that are on, the current choice and keyboard focus. Favorites borrow it. Do not add other uses.
- **Layout:** four pages. Each is a title and up to three surfaces beside the navigation. `pages_windows.go` holds every position.
- **States:** every button has rest, hover, pressed, disabled and keyboard focus. `TestGlassTextContrast` keeps text at 4.5:1 or better on every surface.
- **Cost:** no live blur. A page is drawn once when it changes. Hover, switches and the save light move for well under a second (`motion_windows.go`), follow the Windows animation setting, and the timer stops when they settle. Nothing here runs in the recorder process.
- **Window:** no Windows frame. The top and the navigation pane drag it. Minimize and Close sit at the top right.
- **Sound:** short, soft and made in `sound.go`. Peaks stay near a third of full volume so a save never covers a game.
- **Copy:** say what a button does. Every status has text. Explain a setting in one line beside it.
