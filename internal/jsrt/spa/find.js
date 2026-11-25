// find returns the screen that an address has, as a browser writes it, with
// the parameters of the address; null when it has none. The server looks an
// address up the same way: Site.Spa in skeleton.go.
export function find(screens, pathname) {
  let parts;
  try {
    parts = pathname === "/" ? [] : pathname.slice(1).split("/").map(decodeURIComponent);
  } catch {
    return null; // not an address that was ever encoded
  }
  if (parts.includes("")) return null;
  for (const screen of screens) {
    const params = fit(screen.segments, parts);
    if (params !== null) return { screen, params };
  }
  return null;
}

function fit(segments, parts) {
  const params = {};
  for (let i = 0; i < segments.length; i++) {
    const { text, param, rest } = segments[i];
    if (rest !== undefined) {
      params[rest] = parts.length > i ? parts.slice(i).join("/") : undefined;
      return params;
    }
    if (i >= parts.length || (text !== undefined && text !== parts[i])) return null;
    if (param !== undefined) params[param] = parts[i];
  }
  return parts.length === segments.length ? params : null;
}

// decoded is an address that has a screen, as the table writes addresses.
export function decoded(pathname) {
  return pathname.split("/").map(decodeURIComponent).join("/");
}
