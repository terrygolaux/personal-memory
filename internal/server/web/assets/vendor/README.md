# PDF assets

Local, pinned assets, loaded only when exporting a family tree. No CDN is used.

- `jspdf-4.2.1.umd.min.js`: `jspdf@4.2.1`, npm distribution `dist/jspdf.umd.min.js` from https://github.com/parallax/jsPDF. MIT license in `jspdf-LICENSE`.
- `DejaVuSans.ttf`: `dejavu-fonts-ttf@2.37.3`, npm distribution `ttf/DejaVuSans.ttf` from https://github.com/senotrusov/dejavu-fonts-ttf. License and notices in `DejaVu-LICENSE`.

Only these two runtime assets are served; license and documentation files remain in the source repository. Update the pinned asset route in `web.go` and the loader in `family-pdf.js` together when upgrading jsPDF.
