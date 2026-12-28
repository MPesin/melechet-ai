import { useEffect, useRef, useState, type ReactNode } from "react";

/**
 * A box whose content scrolls sideways when it is wider than the box: a wide
 * table on a narrow screen. While there is more to one side, that edge is
 * shaded, and the box takes focus so the arrow keys scroll it. `label` names
 * it for screen readers then.
 */
export function ScrollX({ className, label, children }: { className?: string; label: string; children: ReactNode }) {
  const body = useRef<HTMLDivElement>(null);
  const [more, setMore] = useState({ left: false, right: false });

  useEffect(() => {
    const el = body.current;
    if (!el) return;
    const measure = () => {
      const max = el.scrollWidth - el.clientWidth;
      // Right-to-left boxes scroll from 0 down to -max.
      const min = getComputedStyle(el).direction === "rtl" ? -max : 0;
      const left = el.scrollLeft - min > 1;
      const right = min + max - el.scrollLeft > 1;
      setMore((m) => (m.left === left && m.right === right ? m : { left, right }));
    };
    measure();
    const sizes = new ResizeObserver(measure);
    sizes.observe(el);
    if (el.firstElementChild) sizes.observe(el.firstElementChild);
    el.addEventListener("scroll", measure, { passive: true });
    return () => {
      sizes.disconnect();
      el.removeEventListener("scroll", measure);
    };
  }, []);

  const scrolls = more.left || more.right;
  const cls = ["scroll-x", more.left && "scroll-x-left", more.right && "scroll-x-right", className].filter(Boolean).join(" ");
  return (
    <div className={cls}>
      <div ref={body} className="scroll-x-body" {...(scrolls ? { tabIndex: 0, role: "region", "aria-label": label } : {})}>
        {children}
      </div>
    </div>
  );
}
