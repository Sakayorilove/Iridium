/** Match the server's CSP sandbox. Give the document its own origin and no parent privileges. */
export function HTMLPreview({ url, name }: { url: string; name: string }) {
  const source = new URL(url, window.location.origin);
  source.searchParams.set("preview", "html");
  return (
    <iframe
      title={name}
      src={source.pathname + source.search}
      loading="lazy"
      sandbox="allow-scripts"
      referrerPolicy="no-referrer"
      className="block h-[min(68dvh,42rem)] min-h-64 w-full border-0"
    />
  );
}
