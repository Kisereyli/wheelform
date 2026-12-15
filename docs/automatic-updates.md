# Automatic updates and version display (0.1.5 development)

- Version by the logo is injected from the launcher build version, not a manually maintained UI label.
- Automatic update checking remains at launch and every six hours. By default verified newer stable installers are downloaded without prompting and staged in memory. They are run in silent upgrade mode only after the editor closes; no automatic editor restart or interruption.
- Auto-update can be disabled in the title bar. Manual checking with automatic mode disabled asks before staging. Toggle changes invalidate in-flight downloads. A quiet failure can be inspected in the Updates button tooltip or in update-result.txt in the app data directory.
- The silent installer requires an existing registered installation and a strictly newer version, locks against a running editor, keeps existing shortcuts, and updates only the application, uninstaller and DisplayVersion. It attempts rollback on failures. The initial install and bootstrap are still interactive.
- Exact official versioned installer URL, mandatory size, SHA-256 and redirect rejection are required. No credentials are stored in the app.
- Pushes affecting the build on main automatically build CI test artifacts using the source version. Tagged and manual builds remain available. This does not publish a public release. The previously agreed real-Windows validation gate is retained.
- A manual migration install may be required for existing prompt-based releases. Windows runtime validation is required before activating the new automatic update path. No live feed has been changed here.
