import "@testing-library/jest-dom/vitest";

// jsdom lacks ResizeObserver, scrollIntoView, and CSS.escape in some versions.
if (typeof globalThis.ResizeObserver === "undefined") {
  globalThis.ResizeObserver = class ResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
}

if (typeof Element !== "undefined" && typeof Element.prototype.scrollIntoView !== "function") {
  Element.prototype.scrollIntoView = function scrollIntoView() {};
}

if (typeof globalThis.CSS === "undefined") {
  (globalThis as unknown as { CSS: { escape: (value: string) => string; supports: () => boolean } }).CSS = {
    escape: (value: string) => value.replace(/([^\w-])/g, "\\$1"),
    supports: () => true
  };
} else {
  if (typeof globalThis.CSS.escape !== "function") {
    globalThis.CSS.escape = (value: string) => value.replace(/([^\w-])/g, "\\$1");
  }
  if (typeof globalThis.CSS.supports !== "function") {
    globalThis.CSS.supports = () => true;
  }
}

if (typeof window !== "undefined" && typeof window.matchMedia !== "function") {
  window.matchMedia = (query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addListener: () => {},
    removeListener: () => {},
    addEventListener: () => {},
    removeEventListener: () => {},
    dispatchEvent: () => false
  });
}
