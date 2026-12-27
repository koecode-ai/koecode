// The stylesheets of the shared controls, imported for their effect (`import "./Button.css"`): Vite bundles them,
// tests ignore them.
declare module "*.css";

/** Images a component shows: Vite gives their URL. */
declare module "*.png" {
  const url: string;
  export default url;
}

/** Vite's glob import: the empty home's drawings (assets/home/) as URLs. */
interface ImportMeta {
  glob<T = unknown>(pattern: string, options: { readonly query?: "?raw" | "?url"; readonly import: "default"; readonly eager: true }): Record<string, T>;
}
