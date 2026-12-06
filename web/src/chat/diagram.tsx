import { useEffect, useId, useState, type ReactNode } from "react";
import { t } from "../i18n";

const MAX_DIAGRAM_LENGTH = 16_384;

let renderer: Promise<typeof import("mermaid").default> | undefined;

function loadRenderer() {
  return renderer ??= import("mermaid").then(({ default: mermaid }) => {
    mermaid.initialize({
      startOnLoad: false,
      securityLevel: "strict",
      htmlLabels: false,
      suppressErrorRendering: true,
      maxTextSize: MAX_DIAGRAM_LENGTH,
      maxEdges: 200,
      secure: [
        "secure", "securityLevel", "startOnLoad", "htmlLabels", "suppressErrorRendering",
        "maxTextSize", "maxEdges", "themeCSS", "themeVariables", "fontFamily", "altFontFamily",
      ],
    });
    return mermaid;
  });
}

/** Display the generated SVG in an image, where links and scripts are inert. */
export function Diagram({ source, fallback }: { source: string; fallback: ReactNode }) {
  const id = useId().replace(/[^a-z0-9_-]/gi, "");
  const [image, setImage] = useState<{ source: string; svg: string; title: string; width?: number }>();

  useEffect(() => {
    if (!source.trim() || source.length > MAX_DIAGRAM_LENGTH) return;
    let current = true;
    void loadRenderer().then(async (mermaid) => {
      if (!current) return;
      const stage = document.createElement("div");
      stage.style.cssText = "position:fixed;inset:0;visibility:hidden;pointer-events:none";
      document.body.append(stage);
      const { svg } = await mermaid.render(`ir-diagram-${id}`, source, stage)
        .finally(() => stage.remove());
      if (!current) return;
      const root = new DOMParser().parseFromString(svg, "image/svg+xml").documentElement;
      if (root.localName !== "svg") return;
      const width = Number(root.getAttribute("viewBox")?.trim().split(/[\s,]+/)[2]);
      setImage({
        source,
        svg: `data:image/svg+xml,${encodeURIComponent(svg)}`,
        title: root.querySelector("title")?.textContent ?? "",
        width: width > 0 ? Math.ceil(width) : undefined,
      });
    }).catch(() => {
      // Malformed diagrams and unavailable renderers leave their source readable.
    });
    return () => { current = false; };
  }, [id, source]);

  if (image?.source !== source) return fallback;
  return (
    <div className="overflow-x-auto rounded-md bg-[white] p-3" tabIndex={0}>
      <img
        alt={image.title || t("msg.diagram")}
        className="block h-auto max-w-none"
        src={image.svg}
        width={image.width}
      />
    </div>
  );
}
