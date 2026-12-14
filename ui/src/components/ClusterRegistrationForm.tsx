import { type FormEvent, useId, useRef, useState } from 'react';
import { type ClusterInput, MAX_KUBECONFIG_BYTES, type Registration } from '../lib/workspacesApi';
import { Button } from './ui/button';
import { Input } from './ui/input';
import { Textarea } from './ui/textarea';

interface Props {
  registration?: Registration;
  busy: boolean;
  onSave: (input: ClusterInput, id?: string) => Promise<boolean>;
  onCancel: () => void;
}

export function ClusterRegistrationForm({ registration, busy, onSave, onCancel }: Props) {
  const formId = useId();
  const [name, setName] = useState(registration?.name ?? '');
  // Keep the edit intent after clearing the kubeconfig so a retry can't silently become a rename.
  const [replacementRequested, setReplacementRequested] = useState(false);
  const [kubeconfig, setKubeconfig] = useState('');
  const [context, setContext] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [reading, setReading] = useState(false);
  const fileInput = useRef<HTMLInputElement>(null);
  const readVersion = useRef(0);
  const needsKubeconfig = !registration || replacementRequested;

  async function readFile(file: File) {
    const version = ++readVersion.current;
    setReplacementRequested(true);
    setError(null);
    setKubeconfig('');
    if (file.size > MAX_KUBECONFIG_BYTES) {
      setError('Kubeconfig must not exceed 512 KiB.');
      setReading(false);
      if (fileInput.current) fileInput.current.value = '';
      return;
    }
    setReading(true);
    try {
      const value = await file.text();
      if (readVersion.current === version) setKubeconfig(value);
    } catch {
      setError('Could not read the kubeconfig file.');
    } finally {
      if (readVersion.current === version) setReading(false);
      if (fileInput.current) fileInput.current.value = '';
    }
  }

  function clearKubeconfig() {
    setKubeconfig('');
    setContext('');
    if (fileInput.current) fileInput.current.value = '';
  }

  function keepCurrentCredentials() {
    clearKubeconfig();
    setReplacementRequested(false);
    setError(null);
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy || reading || !name.trim()) return;
    if (needsKubeconfig && !kubeconfig.trim()) {
      setError('Paste or upload a kubeconfig before saving.');
      return;
    }
    if (new TextEncoder().encode(kubeconfig).length > MAX_KUBECONFIG_BYTES) {
      setError('Kubeconfig must not exceed 512 KiB.');
      return;
    }
    const input: ClusterInput = {
      name: name.trim(),
      ...(kubeconfig ? { kubeconfig, kubernetes: { context } } : {}),
    };
    // Discard form copies before starting the request; never persist credentials in browser storage.
    clearKubeconfig();
    setError(null);
    if (await onSave(input, registration?.id)) {
      onCancel();
    } else if (registration && replacementRequested) {
      setError(
        'Paste or upload the replacement kubeconfig again, or choose Keep existing credentials.',
      );
    }
  }

  return (
    <form onSubmit={submit} className="space-y-4" aria-label="Cluster registration">
      <h2 className="text-lg font-semibold">{registration ? 'Edit cluster' : 'Add cluster'}</h2>
      <label htmlFor={`${formId}-name`} className="block space-y-1">
        <span>Cluster name</span>
        <Input
          id={`${formId}-name`}
          required
          value={name}
          onChange={(event) => setName(event.target.value)}
          disabled={busy}
        />
      </label>
      <label htmlFor={`${formId}-file`} className="block space-y-1">
        <span>Kubeconfig file</span>
        <Input
          id={`${formId}-file`}
          ref={fileInput}
          type="file"
          accept=".yaml,.yml,.json,.kubeconfig"
          disabled={busy || reading}
          onChange={(event) => {
            const file = event.target.files?.[0];
            if (file) void readFile(file);
          }}
        />
      </label>
      <label htmlFor={`${formId}-kubeconfig`} className="block space-y-1">
        <span>{registration ? 'Replacement kubeconfig' : 'Kubeconfig'}</span>
        <Textarea
          id={`${formId}-kubeconfig`}
          required={needsKubeconfig}
          value={kubeconfig}
          onChange={(event) => {
            const value = event.target.value;
            setKubeconfig(value);
            if (value) setReplacementRequested(true);
          }}
          disabled={busy || reading}
          autoComplete="off"
          autoCorrect="off"
          spellCheck={false}
          className="font-mono"
        />
      </label>
      <label htmlFor={`${formId}-context`} className="block space-y-1">
        <span>Context (optional)</span>
        <Input
          id={`${formId}-context`}
          value={context}
          onChange={(event) => {
            const value = event.target.value;
            setContext(value);
            if (value) setReplacementRequested(true);
          }}
          disabled={busy}
        />
      </label>
      <p className="text-sm text-muted-foreground">
        Paste YAML or upload a self-contained kubeconfig (up to 512 KiB). Leave context empty to use
        current-context. The API endpoint is read from the selected context. Use an embedded token
        or client certificate and key; exec authentication and external files are not supported.
        {registration &&
          !replacementRequested &&
          ' Enter only a name to keep existing credentials.'}
      </p>
      {error && <p role="alert">{error}</p>}
      <div className="flex gap-2">
        <Button type="submit" disabled={busy || reading || !name.trim()}>
          {busy ? 'Saving and checking connection…' : 'Save cluster'}
        </Button>
        <Button type="button" variant="outline" disabled={busy} onClick={onCancel}>
          Cancel
        </Button>
        {registration && replacementRequested && (
          <Button
            type="button"
            variant="outline"
            disabled={busy || reading}
            onClick={keepCurrentCredentials}
          >
            Keep existing credentials
          </Button>
        )}
      </div>
    </form>
  );
}
