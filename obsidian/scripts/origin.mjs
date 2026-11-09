// HTTP is permitted only for loopback origins in the development watch build.
export function baseOrigin(value, development = false) {
  const origin = new URL(value);
  const loopback = origin.hostname === 'localhost' || origin.hostname === '[::1]' || /^127\.\d{1,3}\.\d{1,3}\.\d{1,3}$/u.test(origin.hostname);
  if ((origin.protocol !== 'https:' && !(development && loopback && origin.protocol === 'http:')) ||
      origin.pathname !== '/' || origin.username || origin.password || origin.search || origin.hash) {
    throw new Error('REKA_BASE_URL must be an HTTPS origin (loopback HTTP is allowed in development).');
  }
  return origin.origin;
}
