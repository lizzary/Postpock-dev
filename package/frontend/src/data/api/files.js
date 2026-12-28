export const fileUrl = (id) => id ? '/media/' + encodeURIComponent(id) : null;

export const hasPreview = (url) => /^\/media\/[^/]+$/.test(url);

// The service bounds the longer edge. Original URLs stay available to downloads and players.
export function previewUrl(url, pixels) {
  if (!hasPreview(url)) return url;
  return url + (pixels <= 400 ? '/small' : pixels <= 800 ? '/medium' : '/large');
}
