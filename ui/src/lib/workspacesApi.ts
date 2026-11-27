export const MAX_KUBECONFIG_BYTES = 512 * 1024;

export interface AccessCheck {
  name: string;
  passed: boolean;
  code: string;
  message: string;
}

export interface ValidationResult {
  status: 'READY' | 'FAILED';
  checkedAt: string;
  checks: AccessCheck[];
}

export interface Registration {
  id: string;
  workspaceId: string;
  name: string;
  kubernetes: { apiEndpoint: string; context?: string };
  validationStatus: 'PENDING' | 'READY' | 'FAILED';
  lastValidation?: ValidationResult;
}

export interface ClusterInput {
  name: string;
  kubeconfig?: string;
  kubernetes?: { context: string };
}

function registrationsUrl(workspace: string) {
  return `/v1/workspaces/${encodeURIComponent(workspace)}/registrations`;
}

async function request(url: string, token: string | null, method = 'GET', body?: ClusterInput) {
  const response = await fetch(url, {
    method,
    cache: 'no-store',
    headers: {
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
      ...(body ? { 'Content-Type': 'application/json' } : {}),
    },
    ...(body ? { body: JSON.stringify(body) } : {}),
  });
  if (!response.ok) {
    const messages: Record<number, string> = {
      400: 'Invalid registration. Use a self-contained HTTPS kubeconfig with a token or client certificate and key.',
      401: 'Sign in to manage workspace clusters.',
      409: 'The name is already used or the registration changed. Refresh and try again.',
      503: 'Kubeconfig uploads or connection tests are not configured on the server.',
    };
    throw new Error(messages[response.status] ?? 'The cluster request failed. Please try again.');
  }
  return response;
}

export async function fetchRegistrations(token: string | null, workspace: string) {
  const response = await request(registrationsUrl(workspace), token);
  const data: { registrations: Registration[] } = await response.json();
  return data.registrations;
}

export async function saveRegistration(
  token: string | null,
  workspace: string,
  input: ClusterInput,
  id?: string,
) {
  await request(
    id ? `${registrationsUrl(workspace)}/${encodeURIComponent(id)}` : registrationsUrl(workspace),
    token,
    id ? 'PUT' : 'POST',
    input,
  );
}

export async function testRegistration(token: string | null, workspace: string, id: string) {
  const response = await request(
    `${registrationsUrl(workspace)}/${encodeURIComponent(id)}:test`,
    token,
    'POST',
  );
  return (await response.json()) as ValidationResult;
}
