// The package's style sheets, imported for their effect (`import "./sidebar.css"`): Vite bundles them, tests ignore them.
declare module "*.css";

/** Vite's glob import: the agents' icons (assets/agents/) as URLs. */
interface ImportMeta {
  glob<T = unknown>(pattern: string, options: { readonly query: "?raw" | "?url"; readonly import: "default"; readonly eager: true }): Record<string, T>;
}
