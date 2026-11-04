import { useState } from "react";
import type { WorkspaceView } from "./mygo";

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
