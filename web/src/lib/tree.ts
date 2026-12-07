import type { DocumentMeta } from "@/lib/api";

export interface FolderNode {
  kind: "folder";
  name: string;
  path: string;
  children: TreeNode[];
  docCount: number;
}

export interface FileNode {
  kind: "file";
  name: string;
  path: string;
  doc: DocumentMeta;
}

export type TreeNode = FolderNode | FileNode;

interface MutableFolder {
  name: string;
  path: string;
  folders: Map<string, MutableFolder>;
  files: FileNode[];
}

export function buildDocTree(docs: DocumentMeta[]): TreeNode[] {
  const root: MutableFolder = {
    name: "",
    path: "",
    folders: new Map(),
    files: [],
  };

  for (const doc of docs) {
    const parts = doc.path.split("/").filter(Boolean);
    if (parts.length === 0) continue;

    let current = root;
    for (let i = 0; i < parts.length - 1; i++) {
      const seg = parts[i];
      const folderPath = parts.slice(0, i + 1).join("/");
      let next = current.folders.get(seg);
      if (!next) {
        next = {
          name: seg,
          path: folderPath,
          folders: new Map(),
          files: [],
        };
        current.folders.set(seg, next);
      }
      current = next;
    }

    const fileName = parts[parts.length - 1];
    current.files.push({
      kind: "file",
      name: fileName,
      path: doc.path,
      doc,
    });
  }

  return finalizeFolder(root).children;
}

function finalizeFolder(folder: MutableFolder): FolderNode {
  const childFolders = Array.from(folder.folders.values())
    .map(finalizeFolder)
    .sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }));

  const childFiles = [...folder.files].sort((a, b) =>
    a.name.localeCompare(b.name, undefined, { numeric: true }),
  );

  const docCount =
    childFiles.length +
    childFolders.reduce((sum, item) => sum + item.docCount, 0);

  return {
    kind: "folder",
    name: folder.name,
    path: folder.path,
    children: [...childFolders, ...childFiles],
    docCount,
  };
}

export function collectFolderPaths(nodes: TreeNode[]): string[] {
  const out: string[] = [];
  for (const node of nodes) {
    if (node.kind === "folder") {
      out.push(node.path);
      out.push(...collectFolderPaths(node.children));
    }
  }
  return out;
}

export function ancestorFolders(docPath: string): string[] {
  const parts = docPath.split("/").filter(Boolean);
  const out: string[] = [];
  for (let i = 0; i < parts.length - 1; i++) {
    out.push(parts.slice(0, i + 1).join("/"));
  }
  return out;
}

export function parentFolder(docPath: string): string {
  const parts = docPath.split("/").filter(Boolean);
  return parts.slice(0, -1).join("/");
}

export function joinDocPath(folderPath: string, fileName: string): string {
  const trimmedFolder = folderPath.replace(/^\/+|\/+$/g, "");
  const trimmedName = fileName.replace(/^\/+/, "");
  return trimmedFolder ? `${trimmedFolder}/${trimmedName}` : trimmedName;
}

/**
 * Rewrites every stored path that lives below `fromFolder` so it points below
 * `toFolder`. Used after a folder rename to keep expanded-folder state and the
 * open document in sync with the new location.
 */
export function rewriteFolderPrefix(
  paths: Iterable<string>,
  fromFolder: string,
  toFolder: string,
): Set<string> {
  const prefix = `${fromFolder}/`;
  const out = new Set<string>();
  for (const p of paths) {
    if (p === fromFolder) {
      out.add(toFolder);
    } else if (p.startsWith(prefix)) {
      out.add(`${toFolder}/${p.slice(prefix.length)}`);
    } else {
      out.add(p);
    }
  }
  return out;
}

export function filterDocs(docs: DocumentMeta[], query: string): DocumentMeta[] {
  const q = query.trim().toLowerCase();
  if (!q) return docs;
  return docs.filter(
    (d) =>
      d.path.toLowerCase().includes(q) || d.title.toLowerCase().includes(q),
  );
}
