// Every overlay of the app. Their code loads in the background, apart from the page's.
import { Component, useEffect } from 'react';
import { useOverlays } from '../../app/shell.jsx';
import { deferred, useDeferred, warm } from '../lib/deferred.js';

const PANELS = {
  search: deferred(() => import('./search/SearchPalette.jsx')),
  export: deferred(() => import('./export/ExportSheet.jsx')),
  import: deferred(() => import('./importing/ImportDialog.jsx')),
  importResult: deferred(() => import('./importing/ImportResult.jsx')),
  sync: deferred(() => import('./sync/SyncSheet.jsx')),
  updates: deferred(() => import('./updates/UpdatesSheet.jsx')),
  settings: deferred(() => import('./settings/SettingsDialog.jsx')),
  databases: deferred(() => import('./databases/DatabasesDialog.jsx')),
  newAuthor: deferred(() => import('./editors/AuthorDialog.jsx')),
  newPlatform: deferred(() => import('./editors/PlatformDialog.jsx')),
  editPlatform: deferred(() => import('./editors/PlatformDialog.jsx')),
  addPost: deferred(() => import('./editors/PostComposer.jsx')),
  delete: deferred(() => import('./deletion/DeleteDialog.jsx')),
  backup: deferred(() => import('./backup/BackupSheet.jsx')),
  mcp: deferred(() => import('./mcp/McpSheet.jsx')),
  index: deferred(() => import('./indexing/IndexSheet.jsx')),
  welcome: deferred(() => import('./welcome/WelcomeDialog.jsx')),
  lightbox: deferred(() => import('./lightbox/Lightbox.jsx')),
};

export function Overlays() {
  const { stack, close } = useOverlays();
  useEffect(() => warm(Object.values(PANELS)), []);
  return Object.entries(stack).map(([name, entry]) => (
    <OverlayBoundary key={name} onError={() => close(name)} resetKey={entry.nonce}>
      <Slot panel={PANELS[name]} open={entry.open} onClose={() => close(name)} {...entry.props} nonce={entry.nonce} />
    </OverlayBoundary>
  ));
}

/** A window, as soon as its code is here: normally at once, and when opened very early the moment it arrives. */
function Slot({ panel, ...props }) {
  const Panel = useDeferred(panel)?.default;
  return Panel && <Panel {...props} />;
}

/** A failing overlay closes itself instead of taking the page down with it. */
class OverlayBoundary extends Component {
  state = { failed: false };
  static getDerivedStateFromError() { return { failed: true }; }
  componentDidCatch(error) { console.error(error); this.props.onError(); }
  componentDidUpdate(prev) { if (prev.resetKey !== this.props.resetKey && this.state.failed) this.setState({ failed: false }); }
  render() { return this.state.failed ? null : this.props.children; }
}
