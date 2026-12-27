/** Stylesheets a component imports for its side effect; Vite bundles them with the app. */
declare module "*.css";

/** Images a component shows: Vite gives their URL. */
declare module "*.png" {
  const url: string;
  export default url;
}

/** Vite's glob import: the guide's pages and the release notes as text, its illustrations as URLs. */
interface ImportMeta {
  glob<T = unknown>(pattern: string, options: { readonly query: "?raw" | "?url"; readonly import: "default"; readonly eager: true }): Record<string, T>;
}
