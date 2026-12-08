/**
 * Builds the ADR 0023 private invitation link. The server value is the
 * Orbit Server base URL this Console is served under (<base>/console/).
 */
export function orbitServerBaseUrl(location: Location = window.location): string {
  const base = new URL("..", new URL(".", location.href));
  const path = base.pathname.replace(/\/+$/, "");
  return `${base.protocol}//${base.host}${path}`;
}

export function orbitInviteLink(server: string, instanceId: string, code: string): string {
  const query = new URLSearchParams({ server, instance_id: instanceId, code });
  return `orbit://invite?${query.toString()}`;
}

/**
 * Builds the ADR 0030 §3 administrator-issued reset link. It is rendered as a
 * local QR only; the code inside is a one-time credential.
 */
export function orbitResetLink(server: string, instanceId: string, code: string): string {
  const query = new URLSearchParams({ server, instance_id: instanceId, code });
  return `orbit://reset?${query.toString()}`;
}
