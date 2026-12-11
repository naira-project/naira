import { type FormEvent, useId, useState } from 'react';
import { ClusterRegistrationForm } from '../components/ClusterRegistrationForm';
import { Button } from '../components/ui/button';
import { Card, CardContent } from '../components/ui/card';
import { Input } from '../components/ui/input';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '../components/ui/table';
import { useOpenMFPContext } from '../hooks/useOpenMFPContext';
import { useWorkspaceClusters } from '../hooks/useWorkspaceClusters';
import { useWorkspaces } from '../hooks/useWorkspaces';
import type { Registration, Workspace } from '../lib/workspacesApi';

export default function WorkspacesPage() {
  const { token, userId, isReady } = useOpenMFPContext();
  const pageId = useId();
  const account = token ? userId || null : null;
  // If the portal doesn't identify the account, a token change may mean an account switch.
  const fallbackToken = account ? null : token;
  const [session, setSession] = useState({ account, fallbackToken, version: 0 });
  if (session.account !== account || session.fallbackToken !== fallbackToken) {
    setSession({ account, fallbackToken, version: session.version + 1 });
  }
  const scope = `${pageId}:${session.version}`;

  return (
    <main className="min-h-screen space-y-5 bg-background p-6">
      <h1 className="text-xl font-semibold">Workspaces &amp; Clusters</h1>
      <p role="note" className="rounded border border-amber-300 p-3 text-sm">
        Workspaces are private. Workspaces and registrations are lost on backend restart.
        Kubeconfigs cannot be downloaded, and connection tests do not start discovery.
      </p>
      {!isReady ? (
        <p>Loading session…</p>
      ) : token ? (
        <WorkspacePicker key={scope} session={scope} />
      ) : (
        <p>Sign in to manage workspaces.</p>
      )}
    </main>
  );
}

function WorkspacePicker({ session }: { session: string }) {
  const { query, create, removeWorkspace } = useWorkspaces(session);
  const nameInputId = useId();
  const [selected, setSelected] = useState<string | null>(null);
  const [name, setName] = useState('');
  const [workspaceToDelete, setWorkspaceToDelete] = useState<Workspace | null>(null);
  const workspaces = query.data ?? [];
  const workspace = workspaces.find((item) => item.id === selected) ?? workspaces[0];
  const error = removeWorkspace.error ?? create.error ?? query.error;
  const busy = create.isPending || removeWorkspace.isPending;

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!name.trim() || busy || workspaceToDelete) return;
    try {
      const created = await create.mutateAsync(name.trim());
      setSelected(created.id);
      setName('');
    } catch {
      // React Query exposes the error below without losing the name.
    }
  }

  async function confirmWorkspaceDeletion() {
    if (!workspaceToDelete || busy) return;
    try {
      await removeWorkspace.mutateAsync(workspaceToDelete.id);
      setWorkspaceToDelete(null);
      setSelected(null);
    } catch {
      // Keep confirmation open so the user can retry or cancel.
    }
  }

  return (
    <>
      <form aria-label="Create workspace" onSubmit={submit} className="flex items-end gap-2">
        <label htmlFor={nameInputId} className="block space-y-1">
          <span>Workspace name</span>
          <Input
            id={nameInputId}
            required
            disabled={busy || !!workspaceToDelete}
            value={name}
            onChange={(event) => setName(event.target.value)}
          />
        </label>
        <Button type="submit" disabled={!name.trim() || busy || !!workspaceToDelete}>
          Create workspace
        </Button>
      </form>
      {error && <p role="alert">{error.message}</p>}
      {query.isLoading && <p>Loading workspaces…</p>}
      {query.isSuccess && workspaces.length === 0 && <p>No workspaces yet.</p>}
      {workspace && (
        <>
          <label className="block space-y-1">
            <span>Workspace</span>
            <select
              className="block rounded-md border bg-background p-2"
              value={workspace.id}
              disabled={busy || !!workspaceToDelete}
              onChange={(event) => setSelected(event.target.value)}
            >
              {workspaces.map((item) => (
                <option key={item.id} value={item.id}>
                  {item.name}
                </option>
              ))}
            </select>
          </label>
          {!workspaceToDelete && (
            <Button
              variant="outline"
              disabled={busy}
              onClick={() => setWorkspaceToDelete(workspace)}
            >
              Delete workspace
            </Button>
          )}
        </>
      )}
      {workspaceToDelete ? (
        <Card>
          <CardContent className="space-y-2">
            <p>
              Delete {workspaceToDelete.name} and all its cluster registrations? This does not
              delete the Kubernetes clusters themselves.
            </p>
            <div className="flex gap-2">
              <Button
                variant="destructive"
                disabled={busy}
                onClick={() => void confirmWorkspaceDeletion()}
              >
                Confirm workspace deletion
              </Button>
              <Button
                variant="outline"
                disabled={busy}
                onClick={() => {
                  removeWorkspace.reset();
                  setWorkspaceToDelete(null);
                }}
              >
                Cancel workspace deletion
              </Button>
            </div>
          </CardContent>
        </Card>
      ) : (
        workspace && (
          <WorkspaceClusters key={workspace.id} session={session} workspace={workspace} />
        )
      )}
    </>
  );
}

function WorkspaceClusters({ session, workspace }: { session: string; workspace: Workspace }) {
  const clusters = useWorkspaceClusters(session, workspace.id);
  const [editing, setEditing] = useState<Registration | 'new' | null>(null);
  const [deleting, setDeleting] = useState<Registration | null>(null);

  return (
    <section className="space-y-5">
      <header className="flex items-center justify-between gap-4">
        <div>
          <h2 className="text-lg font-semibold">Workspace: {workspace.name}</h2>
          <p className="text-sm text-muted-foreground">
            Register Kubernetes clusters and test access.
          </p>
        </div>
        <div className="flex gap-2">
          <Button
            variant="outline"
            onClick={() => void clusters.refresh()}
            disabled={clusters.busy}
          >
            Refresh
          </Button>
          <Button onClick={() => setEditing('new')} disabled={clusters.busy}>
            Add cluster
          </Button>
        </div>
      </header>
      {clusters.error && <p role="alert">{clusters.error}</p>}
      {deleting && (
        <Card>
          <CardContent className="space-y-2">
            <p>
              Remove {deleting.name} from this workspace? This does not delete the Kubernetes
              cluster.
            </p>
            <div className="flex gap-2">
              <Button
                variant="destructive"
                disabled={clusters.busy}
                onClick={async () => {
                  if (await clusters.deleteRegistration(deleting.id)) setDeleting(null);
                }}
              >
                Confirm removal
              </Button>
              <Button variant="outline" disabled={clusters.busy} onClick={() => setDeleting(null)}>
                Cancel removal
              </Button>
            </div>
          </CardContent>
        </Card>
      )}
      {editing && (
        <Card>
          <CardContent className="space-y-3">
            {editing !== 'new' && (
              <p className="text-sm text-muted-foreground">
                The table shows the test result for saved credentials. A rejected replacement does
                not change that result.
              </p>
            )}
            <ClusterRegistrationForm
              key={editing === 'new' ? 'new' : editing.id}
              registration={editing === 'new' ? undefined : editing}
              busy={clusters.busy}
              onSave={clusters.saveRegistration}
              onCancel={() => setEditing(null)}
            />
          </CardContent>
        </Card>
      )}
      {clusters.loading && <p>Loading clusters…</p>}
      {!clusters.loading && clusters.registrations.length === 0 && <p>No clusters registered.</p>}
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Name</TableHead>
            <TableHead>API endpoint</TableHead>
            <TableHead>Status</TableHead>
            <TableHead>Actions</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {clusters.registrations.map((cluster) => (
            <TableRow key={cluster.id}>
              <TableCell>{cluster.name}</TableCell>
              <TableCell>{cluster.kubernetes.apiEndpoint}</TableCell>
              <TableCell>
                <span>{cluster.validationStatus}</span>
                {cluster.lastValidation && (
                  <ul className="text-xs">
                    {cluster.lastValidation.checks.map((check) => (
                      <li key={check.name}>
                        {check.name}: {check.passed ? 'PASS' : check.code} — {check.message}
                      </li>
                    ))}
                  </ul>
                )}
              </TableCell>
              <TableCell>
                <div className="flex gap-2">
                  <Button
                    variant="outline"
                    disabled={clusters.busy}
                    onClick={() => setEditing(cluster)}
                  >
                    Edit
                  </Button>
                  <Button
                    disabled={clusters.busy}
                    onClick={() => void clusters.testConnection(cluster.id)}
                  >
                    Test connection
                  </Button>
                  <Button
                    variant="outline"
                    disabled={clusters.busy}
                    aria-label={`Remove ${cluster.name}`}
                    onClick={() => {
                      setEditing(null);
                      setDeleting(cluster);
                    }}
                  >
                    Remove
                  </Button>
                </div>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </section>
  );
}
