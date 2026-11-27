import { useState } from 'react';
import { ClusterRegistrationForm } from '../components/ClusterRegistrationForm';
import { Button } from '../components/ui/button';
import { Card, CardContent } from '../components/ui/card';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '../components/ui/table';
import { useWorkspaceClusters } from '../hooks/useWorkspaceClusters';
import type { Registration } from '../lib/workspacesApi';

export default function WorkspacesPage() {
  const clusters = useWorkspaceClusters('test-workspace');
  const [editing, setEditing] = useState<Registration | 'new' | null>(null);

  return (
    <main className="min-h-screen space-y-5 bg-background p-6">
      <header className="flex items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold">Workspace: test-workspace</h1>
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
      <p role="note" className="rounded border border-amber-300 p-3 text-sm">
        Development MVP: all signed-in users share this workspace and can use or replace uploaded
        credentials. Kubeconfigs cannot be downloaded. Registrations are lost on backend restart.
        Registration and connection tests do not start discovery.
      </p>
      {clusters.error && <p role="alert">{clusters.error}</p>}
      {editing && (
        <Card>
          <CardContent>
            <ClusterRegistrationForm
              key={editing === 'new' ? 'new' : editing.id}
              registration={editing === 'new' ? undefined : editing}
              busy={clusters.busy}
              onSave={clusters.save}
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
                  <Button disabled={clusters.busy} onClick={() => void clusters.test(cluster.id)}>
                    Test connection
                  </Button>
                </div>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </main>
  );
}
