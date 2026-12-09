import { useEffect, useMemo, useRef, useState } from 'react';
import type { PDFDocumentProxy, RenderTask } from 'pdfjs-dist';
import workerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url';
import { getPrintPreview, usePreviewMap } from '@/api/engineHooks';
import type { SaveRequest } from '@/api/engine';
import { Button, Spinner } from '@/components';

/** The preview draws the server's PDF locally. No browser plug-in or remote worker is needed. */
export default function PdfPreview({ year, request, version, onLine }: {
  year: number;
  request: SaveRequest | null;
  version: string;
  onLine: (ref: string) => void;
}) {
  const [pdf, setPdf] = useState<PDFDocumentProxy | null>(null);
  const [page, setPage] = useState(1);
  const [zoom, setZoom] = useState(0.7);
  const [traces, setTraces] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [retry, setRetry] = useState(0);
  const [size, setSize] = useState({ width: 0, height: 0 });
  const canvas = useRef<HTMLCanvasElement>(null);
  const requestKey = JSON.stringify(request);
  const stableRequest = useMemo(() => request, [requestKey]);
  const map = usePreviewMap(year, traces && request ? stableRequest : null);

  useEffect(() => {
    setPdf(null);
    setPage(1);
    setError('');
    if (!stableRequest) { setLoading(false); return; }
    const controller = new AbortController();
    let document: PDFDocumentProxy | null = null;
    let task: ReturnType<typeof import('pdfjs-dist').getDocument> | undefined;
    setLoading(true);
    void (async () => {
      try {
        const [bytes, pdfjs] = await Promise.all([
          getPrintPreview(year, stableRequest, controller.signal),
          import('pdfjs-dist'),
        ]);
        if (controller.signal.aborted) return;
        pdfjs.GlobalWorkerOptions.workerSrc = workerUrl;
        task = pdfjs.getDocument({ data: bytes });
        document = await task.promise;
        if (controller.signal.aborted) { await task.destroy(); document = null; return; }
        setPdf(document);
      } catch (e) {
        if (!controller.signal.aborted) setError((e as Error).message);
      } finally {
        if (!controller.signal.aborted) setLoading(false);
      }
    })();
    return () => {
      controller.abort();
      if (task) void task.destroy();
    };
  }, [year, stableRequest, version, retry]);

  useEffect(() => {
    if (!pdf || !canvas.current) return;
    let cancelled = false;
    let rendering: RenderTask | undefined;
    void (async () => {
      try {
        const p = await pdf.getPage(page);
        if (cancelled || !canvas.current) return;
        const viewport = p.getViewport({ scale: zoom });
        const ratio = window.devicePixelRatio || 1;
        const c = canvas.current;
        c.width = Math.ceil(viewport.width * ratio);
        c.height = Math.ceil(viewport.height * ratio);
        c.style.width = `${viewport.width}px`;
        c.style.height = `${viewport.height}px`;
        setSize({ width: viewport.width, height: viewport.height });
        rendering = p.render({ canvas: c, viewport, transform: ratio === 1 ? undefined : [ratio, 0, 0, ratio, 0, 0] });
        await rendering.promise;
      } catch (e) {
        if (!cancelled && (e as Error).name !== 'RenderingCancelledException') setError((e as Error).message);
      }
    })();
    return () => { cancelled = true; rendering?.cancel(); };
  }, [pdf, page, zoom]);

  const mapped = map.data?.pages.find((p) => p.page === page);
  return <section className="sxt-panel sxt-print-preview" aria-label="PDF preview">
    <h3>Preview</h3>
    <p className="sxt-print-muted">Pages are pictures of the filled IRS PDF. Preview copies are drafts; identity numbers are masked.</p>
    {!request && <p>Choose a return file to preview. The planning report is saved as its own PDF.</p>}
    {error && <div role="alert" className="sxt-error">{error}<Button label="Try again" onClick={() => setRetry((n) => n + 1)} /></div>}
    {loading && <Spinner label="Making the preview…" />}
    {pdf && <>
      <div className="sxt-toolbar sxt-print-preview-tools">
        <Button small label="Previous page" disabled={page <= 1} onClick={() => setPage((n) => n - 1)} />
        <span aria-live="polite">Page {page} of {pdf.numPages}</span>
        <Button small label="Next page" disabled={page >= pdf.numPages} onClick={() => setPage((n) => n + 1)} />
        <label>Zoom <select value={zoom} onChange={(e) => setZoom(Number(e.target.value))}>
          <option value={0.5}>50%</option><option value={0.7}>70%</option><option value={1}>100%</option><option value={1.25}>125%</option><option value={1.5}>150%</option>
        </select></label>
      </div>
      <div className="sxt-print-canvas-scroll"><div className="sxt-print-page" style={{ width: size.width, height: size.height }}>
        <canvas ref={canvas} aria-label={`PDF page ${page} of ${pdf.numPages}`} role="img" />
        {traces && mapped?.boxes.map((box, i) => <button key={`${box.ref}:${i}`} type="button"
          className={`sxt-print-trace sxt-print-trace-${box.family}`}
          style={{ left: `${box.x / mapped.width * 100}%`, top: `${box.y / mapped.height * 100}%`, width: `${box.w / mapped.width * 100}%`, height: `${box.h / mapped.height * 100}%` }}
          aria-label={`${box.ref}: ${box.text}. Explain where this amount came from.`}
          title={`${box.ref}: ${box.text}`} onClick={() => onLine(box.ref)} />)}
      </div></div>
      <label className="sxt-print-check"><input type="checkbox" checked={traces} onChange={(e) => setTraces(e.target.checked)} />Show where amounts came from (on screen only)</label>
      {map.error && traces && <p role="alert" className="sxt-error">The source highlights could not be read: {(map.error as Error).message}</p>}
    </>}
  </section>;
}
