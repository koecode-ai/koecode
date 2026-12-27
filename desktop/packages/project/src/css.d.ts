// The package's style sheets, imported for their effect (`import "./terminal.css"`): Vite bundles them, tests ignore them.
declare module "*.css";
// A file of the build by its address (`import url from "…?url"`, Vite): pdf.js's worker.
declare module "*?url" {
  const url: string;
  export default url;
}
