// node research/export-labels.ts > research/bert/labels.json
import { TAG_TREE, type TagNode } from "../src/tags.ts";

const paths: string[] = [];
function walk(level: Record<string, TagNode>, prefix: string[]) {
  for (const [key, node] of Object.entries(level)) {
    const path = [...prefix, key];
    paths.push(path.join("/"));
    if (node.children) walk(node.children, path);
  }
}
walk(TAG_TREE, []);
console.log(JSON.stringify(paths, null, 2));
