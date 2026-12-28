import { Suspense, ViewTransition, useEffect, useLayoutEffect, useState } from 'react';
import { preloadPage, useAccess, useSettings, useUseClock } from '../bridge/index.js';
import { I18nProvider } from '../i18n/index.jsx';
import { OverlayProvider, PageMetaProvider, useOverlays } from './shell.jsx';
import { currentRoute, useRoute } from './router.jsx';
import { pointOut } from '../ui/lib/motion.js';
import { stickTop } from '../ui/lib/stick.js';
import { useNarrow } from '../ui/lib/useNarrow.js';
import { BottomBar } from '../ui/layout/BottomBar.jsx';
import { TopBar } from '../ui/layout/TopBar.jsx';
import { PageErrorBoundary, PageFallback } from '../ui/layout/PageStates.jsx';
import { Toaster } from '../ui/components/feedback.jsx';
import { Overlays } from '../ui/features/Overlays.jsx';
import { ContextMenu } from '../ui/features/menu/ContextMenu.jsx';
import { HomePage } from '../ui/pages/home/HomePage.jsx';
import { AuthorPage } from '../ui/pages/author/AuthorPage.jsx';
import { PostPage } from '../ui/pages/post/PostPage.jsx';
import { StatsPage } from '../ui/pages/stats/StatsPage.jsx';
import { FavoritesPage } from '../ui/pages/favorites/FavoritesPage.jsx';
import { MultimediaPage, prepareMultimedia } from '../ui/pages/multimedia/MultimediaPage.jsx';
import { LoginPage } from '../ui/pages/login/LoginPage.jsx';

export function App() {
  const settings = useSettings();
  useLayoutEffect(() => {
    const root = document.documentElement;
    root.dataset.theme = settings.theme;
    root.lang = settings.language;
    try { localStorage.setItem('postpock.ui.theme', settings.theme); } catch { /* first paint falls back to light */ }
  }, [settings.theme, settings.language]);

  return (
    <I18nProvider lang={settings.language}>
      <Gate />
      <Toaster />
    </I18nProvider>
  );
}

/**
 * What stands between opening the app and the library. Its first page is loaded before it is shown, so it arrives
 * whole and simply fades in: revealed by Suspense instead, it would run a page transition with no page to leave.
 * With password login on, the library opens only for a signed-in session. After a successful sign-in the login page
 * stays a moment longer to settle into the home page (`opening`), then hands over.
 */
function Gate() {
  const { locked } = useAccess();
  const [phase, setPhase] = useState(locked ? 'login' : 'loading');     // loading → loaded · login → entered
  if (locked && phase !== 'login') setPhase('login');
  useEffect(() => {
    if (phase !== 'loading') return undefined;
    let alive = true;
    const route = currentRoute();
    (route.name === 'multimedia' ? prepareMultimedia(route) : preloadPage(route)).then(() => { if (alive) setPhase('loaded'); });
    return () => { alive = false; };
  }, [phase]);
  if (phase === 'loading') return <PageFallback />;
  if (phase === 'login') return <LoginPage opening={!locked} onOpened={() => setPhase('entered')} />;
  return <Library fadeIn={phase === 'loaded'} />;
}

function Library({ fadeIn }) {
  // one route for the bar and the page: they change in the same commit, so the page transition sees both new
  const route = useRoute();
  const narrow = useNarrow();
  useUseClock();
  return (
    <OverlayProvider>
      <PageMetaProvider>
        <Shortcuts />
        <div className={fadeIn ? 'fade-in' : undefined}>
          <TopBar route={route} />
          <Pages route={route} />
          {narrow && <BottomBar route={route} />}
        </div>
        <Overlays />
        <ContextMenu />
      </PageMetaProvider>
    </OverlayProvider>
  );
}

function Pages({ route }) {
  useLayoutEffect(() => {
    if (route.scroll == null) return;
    const place = route.to && document.querySelector(route.to);
    window.scrollTo(0, place ? place.getBoundingClientRect().top + window.scrollY - stickTop() - (place.matches('[data-file]') ? 120 : 0) : route.scroll);
    if (place?.matches('[data-file]')) pointOut(place);            // one file in a post
  }, [route]);
  return (
    <PageErrorBoundary resetKey={route.key}>
      <Suspense fallback={<PageFallback />}>
        <ViewTransition key={route.key} default="none" enter="page-in" exit="page-out">
          <main>
            {route.name === 'home' && <HomePage />}
            {route.name === 'author' && <AuthorPage id={route.id} />}
            {route.name === 'post' && <PostPage id={route.id} />}
            {route.name === 'favorites' && <FavoritesPage />}
            {route.name === 'stats' && <StatsPage platformId={route.platformId} authorId={route.authorId} />}
            {route.name === 'multimedia' && <MultimediaPage platformId={route.platformId} authorId={route.authorId} />}
          </main>
        </ViewTransition>
        <FirstRun />
      </Suspense>
    </PageErrorBoundary>
  );
}

/** The first launch walks through the setup. Rendered with the page, so that it opens over it, not before it. */
function FirstRun() {
  const { firstRun } = useAccess();
  const { open } = useOverlays();
  useEffect(() => { if (firstRun) open('welcome'); }, [firstRun, open]);
  return null;
}

/** Ctrl/Cmd K or "/" opens search anywhere (except where they mean something else, as in the text editor). */
function Shortcuts() {
  const { open } = useOverlays();
  useEffect(() => {
    const onKey = (e) => {
      if (e.defaultPrevented) return;
      const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName) || e.target.isContentEditable;
      if ((e.key === 'k' && (e.metaKey || e.ctrlKey)) || (e.key === '/' && !typing)) { e.preventDefault(); open('search'); }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open]);
  return null;
}
