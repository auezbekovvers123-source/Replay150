# Replay150 Studio

Studio is a quiet, dark control panel for a game recorder. It is dark because it sits beside games, often at night. The time ruler is the main visual element. Keep settings and saved footage visually distinct.

- **Type:** Segoe UI, scaled with the display. 44px for buffered time, 28px for page titles, 16px for the rest. Semibold marks titles, the primary button and the current page only. Supporting text is muted, not smaller.
- **Color:** charcoal surfaces and white text. Mint has three jobs: buffered footage, the one primary button on a page, and a 3px bar on the current page or choice. Favorites and keyboard focus borrow it. Do not add other uses.
- **Surfaces:** rail, page, field and raised button. No gradients, shadows, blur, nested panels or decorative icons. Square corners, because GDI draws curves without smoothing.
- **States:** every button has rest, hover, pressed, disabled and keyboard focus. Text keeps at least 4.5:1 contrast and drop-down borders 3:1.
- **Cost:** nothing animates. Paint only what changed, use stock drawing objects, and load no images except clip thumbnails.
- **Copy:** say what a button does. Every status has text. Show the save warning only after edits.
