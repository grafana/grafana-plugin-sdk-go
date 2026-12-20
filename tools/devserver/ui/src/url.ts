// The page keeps its tab and the open endpoint in the URL's query, so a link or a reload opens
// the same view.

// urlParam returns the query parameter name of the page's URL.
export function urlParam(name: string): string | undefined {
  return new URLSearchParams(window.location.search).get(name) ?? undefined;
}

// setURLParam sets the query parameter name of the page's URL, or removes it when value is
// undefined, without adding a history entry.
export function setURLParam(name: string, value: string | undefined) {
  const url = new URL(window.location.href);
  if (value === undefined) {
    url.searchParams.delete(name);
  } else {
    url.searchParams.set(name, value);
  }
  window.history.replaceState(null, '', url);
}
