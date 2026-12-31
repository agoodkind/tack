package reference

import (
	"os"
	"strings"

	"goodkind.io/tack/ci/internal/image/environment"
)

const latestTag = "latest"

// tagInputs stores the workflow values used to form image references.
type tagInputs struct {
	registry, owner, shortCommit, commit, refType string
}

// WriteTags writes one image reference per line to IMAGE_TAG_FILE.
//
// Each build writes short and full commit tags. It also writes its branch
// or Git tag unless it is latest.
// A separate publication step updates latest after both image indexes exist.
//
// A main branch build produces this layout:
//
//	<registry>/<owner>/<image>:<short commit>
//	<registry>/<owner>/<image>:<full commit>
//	<registry>/<owner>/<image>:main
func WriteTags() error {
	image, err := environment.Required("IMAGE_NAME")
	if err != nil {
		return &os.PathError{Op: "read image tag input", Path: "IMAGE_NAME", Err: err}
	}

	references, err := Tags(image)
	if err != nil {
		return err
	}

	path, err := environment.Required("IMAGE_TAG_FILE")
	if err != nil {
		return &os.PathError{Op: "read image tag file", Path: "IMAGE_TAG_FILE", Err: err}
	}

	return writeFile(path, strings.Join(references, "\n")+"\n")
}

// Tags returns the release tags for one image.
//
// Each build uses both commit lengths and the branch or release tag.
//
//	ghcr.io/agoodkind/tack-server:main
func Tags(image string) ([]string, error) {
	var input tagInputs

	for _, item := range []struct {
		key   string
		value *string
	}{
		{"REGISTRY", &input.registry},
		{"IMAGE_OWNER", &input.owner},
		{"COMMIT_SHORT", &input.shortCommit},
		{"GITHUB_SHA", &input.commit},
		{"GITHUB_REF_TYPE", &input.refType},
	} {
		value, err := environment.Required(item.key)
		if err != nil {
			return nil, &os.PathError{Op: "read image tag input", Path: item.key, Err: err}
		}

		*item.value = value
	}

	base := input.registry + "/" + input.owner + "/" + image
	references := []string{base + ":" + input.shortCommit, base + ":" + input.commit}

	refNameKey := "BRANCH_NAME"
	refNameOperation := "read image tag branch name"
	if input.refType == "tag" {
		refNameKey = "GITHUB_REF_NAME"
		refNameOperation = "read image tag ref name"
	}

	name, err := environment.Required(refNameKey)
	if err != nil {
		return nil, &os.PathError{Op: refNameOperation, Path: refNameKey, Err: err}
	}

	if name != latestTag {
		references = append(references, base+":"+strings.ReplaceAll(name, "/", "-"))
	}

	return references, nil
}
