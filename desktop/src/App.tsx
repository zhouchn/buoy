import { useState } from "react";

interface WorkspaceView {
  name: string;
  dir: string;
  targets: { id: string; labels: Record<string, string> }[];
  suites: { name: string; caseCount: number }[];
  warnings: string[];
}

export function App() {
  const [workspace, setWorkspace] = useState<WorkspaceView | null>(null);

  if (!workspace) {
    return (
      <div className="shell">
        <p className="placeholder">Buoy</p>
      </div>
    );
  }

  return (
    <div className="shell">
      <h1>{workspace.name}</h1>
      <p>{workspace.targets.length} 个目标</p>
    </div>
  );
}
