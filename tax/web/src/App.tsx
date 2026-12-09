// App root: data provider, message boxes, toasts, startup flow (the household asked for in the
// address with ?household=<id>, else reopen the last household, else the start screen) and the
// application frame.
import { lazy, Suspense, useEffect, useState } from 'react';
import { QueryClientProvider } from '@tanstack/react-query';
import { api } from '@/api/client';
import type { HouseholdSummary } from '@/api/types';
import { queryClient } from '@/api/hooks';
import { DialogHost } from '@/components/dialogs';
import { ToastHost, toast } from '@/components/toast';
import { AppFrame } from '@/shell/AppFrame';
import { useSession, getLastHouseholdId, forgetRecentHousehold } from '@/state/session';

const StartScreen = lazy(() => import('@/modules/households/StartScreen'));

let bootPromise: Promise<void> | null = null;

/** Takes ?household=<id> off the address (set by a link or the desktop app) and returns it. */
function takeHouseholdParam(): string | null {
  try {
    const url = new URL(window.location.href);
    if (!url.searchParams.has('household')) return null;
    const id = (url.searchParams.get('household') ?? '').trim();
    url.searchParams.delete('household');
    window.history.replaceState(window.history.state, '', url.pathname + url.search + url.hash);
    return id || null;
  } catch {
    return null;
  }
}

/**
 * Startup (once per page load). A household asked for in the address (?household=) wins; without
 * it the household that was open last is reopened. An id that is not in the data folder leaves the
 * start screen (and is forgotten as the last household). A file the server can't open (made by a
 * newer SerieX Tax, damaged, being restored) is not tried: the start screen shows its row and why.
 */
function boot(): Promise<void> {
  if (!bootPromise) {
    bootPromise = (async () => {
      try {
        const wanted = takeHouseholdParam();
        const id = wanted ?? getLastHouseholdId();
        if (!id) return;
        const list = await api.global.get<HouseholdSummary[]>('/households', { noPrompt: true });
        const row = Array.isArray(list) ? list.find((h) => h.id === id) : undefined;
        if (row?.error) {
          // kept as the last household: a newer file opens once SerieX is updated
          if (wanted) toast(`The household asked for when SerieX Tax started can't be opened. ${row.error}`, { kind: 'warning', duration: 9000 });
        } else if (row) {
          await useSession.getState().openHousehold(id);
        } else if (!wanted) {
          forgetRecentHousehold(id);
        } else {
          // a link or the desktop app asked for a household that is not in the data folder
          toast('The household asked for when SerieX Tax started is not in its data folder. It may have been deleted or moved. Pick one below.', {
            kind: 'warning',
            duration: 9000,
          });
        }
      } catch {
        /* server unreachable: the start screen says so */
      }
    })();
  }
  return bootPromise;
}

export default function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <Root />
      <DialogHost />
      <ToastHost />
    </QueryClientProvider>
  );
}

function Root() {
  const householdId = useSession((s) => s.householdId);
  const opening = useSession((s) => s.opening);
  const openingName = useSession((s) => s.openingName);
  const [booted, setBooted] = useState(false);

  useEffect(() => {
    let alive = true;
    boot().finally(() => alive && setBooted(true));
    return () => {
      alive = false;
    };
  }, []);

  const showStart = booted && !householdId && !opening;

  return (
    <AppFrame>
      {showStart && (
        <div className="sx-nocompany-layer">
          <Suspense fallback={null}>
            <StartScreen />
          </Suspense>
        </div>
      )}
      {(opening || !booted) && <div className="sx-opening">{openingName ? `Opening ${openingName}...` : 'Opening SerieX Tax...'}</div>}
    </AppFrame>
  );
}
