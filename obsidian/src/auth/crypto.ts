export function nonce(): string {
  return base64url(crypto.getRandomValues(new Uint8Array(32)));
}
function base64url(bytes: Uint8Array): string {
  return btoa(String.fromCharCode(...bytes)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}
export async function digest(content: string): Promise<Uint8Array> {
  return new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(content)));
}
export async function rawHash(content: string): Promise<string> {
  return [...await digest(content)].map(byte => byte.toString(16).padStart(2, '0')).join('');
}
export async function challenge(verifier: string): Promise<string> {
  return base64url(await digest(verifier));
}
