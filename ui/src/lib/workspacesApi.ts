export const MAX_KUBECONFIG_BYTES = 512 * 1024;

export interface Workspace {
  id: string;
  name: string;
}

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

function replacementError(checks: unknown): string {
  const failures = Array.isArray(checks)
    ? checks.filter((check) => typeof check === 'object' && check !== null && check.passed !== true)
    : [];
  const kept = 'Existing credentials and the saved test result were kept.';
  // Use only known codes and check names; never display response messages as-is.
  if (failures.some((check) => check.code === 'CLUSTER_CHANGED')) {
    return `Replacement rejected: the kubeconfig points to a different cluster. ${kept}`;
  }
  const deniedResources = ['namespaces', 'deployments', 'services'].filter((name) =>
    failures.some((check) => check.name === name && check.code === 'FORBIDDEN'),
  );
  if (deniedResources.length > 0) {
    return `Replacement rejected: the new credentials cannot list ${deniedResources.join(', ')} (FORBIDDEN). ${kept}`;
  }
  return `Replacement rejected: the new kubeconfig did not pass the connection test. ${kept}`;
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
    if (response.status === 422 && method === 'PUT' && body?.kubeconfig) {
      const details: { validation?: { checks?: unknown[] } } | null = await response
        .json()
        .catch(() => null);
      throw new Error(replacementError(details?.validation?.checks));
    }
    const messages: Record<number, string> = {
      400:
        url === '/v1/workspaces'
          ? 'Invalid workspace name. Use up to 128 bytes without control characters.'
          : 'Invalid registration. Use a self-contained HTTPS kubeconfig with a token or client certificate and key.',
      401: 'Sign in to manage workspace clusters.',
      404: 'The workspace or cluster was not found.',
      409: 'The name is already used or the registration changed. Refresh and try again.',
      503: 'Kubeconfig uploads or connection tests are not configured on the server.',
    };
    throw new Error(messages[response.status] ?? 'The request failed. Please try again.');
  }
  return response;
}

export async function fetchWorkspaces(token: string | null) {
  const response = await request('/v1/workspaces', token);
  const data: { workspaces: Workspace[] } = await response.json();
  return data.workspaces;
}

export async function createWorkspace(token: string | null, name: string) {
  const response = await request('/v1/workspaces', token, 'POST', { name });
  return (await response.json()) as Workspace;
}

export async function deleteWorkspace(token: string | null, workspace: string) {
  await request(`/v1/workspaces/${encodeURIComponent(workspace)}`, token, 'DELETE');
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

export async function deleteRegistration(token: string | null, workspace: string, id: string) {
  await request(`${registrationsUrl(workspace)}/${encodeURIComponent(id)}`, token, 'DELETE');
}
