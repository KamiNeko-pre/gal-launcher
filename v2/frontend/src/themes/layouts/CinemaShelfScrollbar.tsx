import React from "react";
import {
  horizontalScrollbarMetrics,
  scrollLeftFromThumbPosition
} from "../../domain/horizontalScroll";

export function CinemaShelfScrollbar({
  scrollRef,
  itemCount
}: {
  scrollRef: React.RefObject<HTMLDivElement | null>;
  itemCount: number;
}) {
  const trackRef = React.useRef<HTMLDivElement | null>(null);
  const dragRef = React.useRef<{ pointerX: number; thumbLeft: number } | null>(null);
  const [metrics, setMetrics] = React.useState(() => horizontalScrollbarMetrics(0, 0, 0));

  const sync = React.useCallback(() => {
    const element = scrollRef.current;
    if (!element) return;
    setMetrics(horizontalScrollbarMetrics(element.scrollWidth, element.clientWidth, element.scrollLeft));
  }, [scrollRef]);

  React.useEffect(() => {
    const element = scrollRef.current;
    if (!element) return;

    const frame = window.requestAnimationFrame(sync);
    const observer = new ResizeObserver(sync);
    observer.observe(element);
    element.addEventListener("scroll", sync, { passive: true });
    return () => {
      window.cancelAnimationFrame(frame);
      observer.disconnect();
      element.removeEventListener("scroll", sync);
    };
  }, [itemCount, scrollRef, sync]);

  const thumbStyle = {
    width: `max(48px, ${metrics.viewportRatio * 100}%)`,
    left: `${metrics.scrollRatio * 100}%`,
    transform: `translateX(-${metrics.scrollRatio * 100}%)`
  };

  const moveToThumbPosition = (thumbLeft: number) => {
    const element = scrollRef.current;
    const track = trackRef.current;
    const thumb = track?.querySelector<HTMLElement>(".cinema-scrollbar-thumb");
    if (!element || !track || !thumb) return;
    element.scrollLeft = scrollLeftFromThumbPosition(
      thumbLeft,
      metrics.maxScroll,
      track.clientWidth,
      thumb.offsetWidth
    );
  };

  return (
    <div
      ref={trackRef}
      className={`cinema-scrollbar ${metrics.hasOverflow ? "active" : "disabled"}`}
      role="scrollbar"
      aria-label="拖动浏览游戏列表"
      aria-orientation="horizontal"
      aria-valuemin={0}
      aria-valuemax={Math.round(metrics.maxScroll)}
      aria-valuenow={Math.round(metrics.scrollRatio * metrics.maxScroll)}
      tabIndex={metrics.hasOverflow ? 0 : -1}
      onPointerDown={(event) => {
        if (event.target !== event.currentTarget || !metrics.hasOverflow) return;
        const track = trackRef.current;
        const thumb = track?.querySelector<HTMLElement>(".cinema-scrollbar-thumb");
        if (!track || !thumb) return;
        moveToThumbPosition(event.clientX - track.getBoundingClientRect().left - thumb.offsetWidth / 2);
      }}
      onKeyDown={(event) => {
        const element = scrollRef.current;
        if (!element || !metrics.hasOverflow) return;
        const step = Math.max(80, element.clientWidth * 0.2);
        if (event.key === "ArrowLeft") element.scrollLeft -= step;
        else if (event.key === "ArrowRight") element.scrollLeft += step;
        else if (event.key === "PageUp") element.scrollLeft -= element.clientWidth * 0.9;
        else if (event.key === "PageDown") element.scrollLeft += element.clientWidth * 0.9;
        else if (event.key === "Home") element.scrollLeft = 0;
        else if (event.key === "End") element.scrollLeft = metrics.maxScroll;
        else return;
        event.preventDefault();
      }}
    >
      <div
        className="cinema-scrollbar-thumb"
        style={thumbStyle}
        onPointerDown={(event) => {
          if (!metrics.hasOverflow) return;
          const track = trackRef.current;
          if (!track) return;
          event.currentTarget.setPointerCapture(event.pointerId);
          dragRef.current = {
            pointerX: event.clientX,
            thumbLeft: event.currentTarget.getBoundingClientRect().left - track.getBoundingClientRect().left
          };
          event.preventDefault();
        }}
        onPointerMove={(event) => {
          if (!dragRef.current) return;
          moveToThumbPosition(dragRef.current.thumbLeft + event.clientX - dragRef.current.pointerX);
        }}
        onPointerUp={(event) => {
          dragRef.current = null;
          if (event.currentTarget.hasPointerCapture(event.pointerId)) {
            event.currentTarget.releasePointerCapture(event.pointerId);
          }
        }}
        onPointerCancel={() => {
          dragRef.current = null;
        }}
      />
    </div>
  );
}
