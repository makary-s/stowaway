// Command editors writes the checkout’s VS Code extension to stdout as a VSIX.
package main

import (
	"archive/zip"
	"embed"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"strings"
)

//go:embed vscode/package.json vscode/README.md vscode/src/*.js vscode/media/*.png vscode/media/*.woff
var vscode embed.FS

type Extension struct {
	Name, Publisher, Version, DisplayName, Description string
	Engines                                            struct{ VSCode string }
}

func main() {
	log.SetFlags(0)
	ext, err := VSCode()
	if err != nil {
		log.Fatal(err)
	}
	if len(os.Args) > 1 && os.Args[1] != "vscode-v"+ext.Version {
		log.Fatalf("Expected tag vscode-v%s to match integrations/editors/vscode/package.json", ext.Version)
	}
	if err := ext.WriteVSIX(os.Stdout); err != nil {
		log.Fatal(err)
	}
}

func VSCode() (Extension, error) {
	var ext Extension
	data, err := vscode.ReadFile("vscode/package.json")
	if err != nil {
		return ext, err
	}
	if err = json.Unmarshal(data, &ext); err != nil {
		return ext, err
	}
	if ext.Name != "stowaway" || ext.Publisher != "makary-s" || ext.Version == "" || ext.Engines.VSCode == "" {
		return ext, errors.New("Check the extension ID, version and VS Code engine in integrations/editors/vscode/package.json.")
	}
	return ext, nil
}

func escape(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// VS Code reads package.json from a VSIX (an Open Packaging Convention ZIP).
// Keep the envelope in sync with the same metadata used for status checks.
func (e Extension) WriteVSIX(out io.Writer) error {
	z := zip.NewWriter(out)
	files, err := fs.Sub(vscode, "vscode")
	if err != nil {
		return err
	}
	err = fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		w, err := z.Create("extension/" + name)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	})
	if err != nil {
		return err
	}
	types, err := z.Create("[Content_Types].xml")
	if err != nil {
		return err
	}
	if _, err = io.WriteString(types, contentTypes); err != nil {
		return err
	}
	manifest, err := z.Create("extension.vsixmanifest")
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintf(manifest, vsixManifest, escape(e.Name), escape(e.Version), escape(e.Publisher), escape(e.DisplayName), escape(e.Description), escape(e.Engines.VSCode)); err != nil {
		return err
	}
	return z.Close()
}

const contentTypes = `<?xml version="1.0" encoding="utf-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="js" ContentType="application/javascript"/>
  <Default Extension="json" ContentType="application/json"/>
  <Default Extension="md" ContentType="text/markdown"/>
  <Default Extension="png" ContentType="image/png"/>
  <Default Extension="woff" ContentType="font/woff"/>
  <Default Extension="vsixmanifest" ContentType="text/xml"/>
</Types>`

const vsixManifest = `<?xml version="1.0" encoding="utf-8"?>
<PackageManifest Version="2.0.0" xmlns="http://schemas.microsoft.com/developer/vsx-schema/2011">
  <Metadata>
    <Identity Language="en-US" Id="%s" Version="%s" Publisher="%s"/>
    <DisplayName>%s</DisplayName>
    <Description xml:space="preserve">%s</Description>
    <Properties>
      <Property Id="Microsoft.VisualStudio.Code.Engine" Value="%s"/>
      <Property Id="Microsoft.VisualStudio.Code.ExtensionKind" Value="workspace"/>
    </Properties>
  </Metadata>
  <Installation><InstallationTarget Id="Microsoft.VisualStudio.Code"/></Installation>
  <Dependencies/>
  <Assets>
    <Asset Type="Microsoft.VisualStudio.Code.Manifest" Path="extension/package.json" Addressable="true"/>
    <Asset Type="Microsoft.VisualStudio.Services.Icons.Default" Path="extension/media/stowaway.png" Addressable="true"/>
    <Asset Type="Microsoft.VisualStudio.Services.Content.Details" Path="extension/README.md" Addressable="true"/>
  </Assets>
</PackageManifest>`
