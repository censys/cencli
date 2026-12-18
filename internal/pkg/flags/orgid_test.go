package flags

import (
	"testing"

	"github.com/google/uuid"
	"github.com/samber/mo"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/censys/cencli/internal/pkg/domain/identifiers"
)

func TestOrgIDFlag(t *testing.T) {
	validUUID := uuid.MustParse("123e4567-e89b-12d3-a456-426614174000")
	validOrgID := identifiers.NewOrganizationID(validUUID)

	tests := []struct {
		name          string
		args          []string
		expectedValue OrgSelection
		expectError   bool
		expectedError error
	}{
		{
			name:          "valid org id",
			args:          []string{"--org-id", "123e4567-e89b-12d3-a456-426614174000"},
			expectedValue: OrgSelection{OrgID: mo.Some(validOrgID)},
			expectError:   false,
		},
		{
			name:          "invalid org id",
			args:          []string{"--org-id", "invalid"},
			expectedValue: OrgSelection{},
			expectError:   true,
			expectedError: NewInvalidUUIDFlagError("org-id", "invalid"),
		},
		{
			name:          "flag not set",
			args:          []string{},
			expectedValue: OrgSelection{},
			expectError:   false,
		},
		{
			name:          "no org",
			args:          []string{"--no-org"},
			expectedValue: OrgSelection{NoOrg: true},
			expectError:   false,
		},
		{
			name:          "empty org id and no org together",
			args:          []string{"--org-id=", "--no-org"},
			expectedValue: OrgSelection{},
			expectError:   true,
			expectedError: NewConflictingFlagsError("org-id", "no-org"),
		},
		{
			name:          "malformed org id and no org together",
			args:          []string{"--org-id", "nope", "--no-org"},
			expectedValue: OrgSelection{},
			expectError:   true,
			expectedError: NewConflictingFlagsError("org-id", "no-org"),
		},
		{
			name:          "org id and no org together",
			args:          []string{"--org-id", "123e4567-e89b-12d3-a456-426614174000", "--no-org"},
			expectedValue: OrgSelection{},
			expectError:   true,
			expectedError: NewConflictingFlagsError("org-id", "no-org"),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cmd := &cobra.Command{}
			orgFlag := NewOrgIDFlag(cmd.Flags(), true)
			cmd.SetArgs(tc.args)
			cmd.Run = func(cmd *cobra.Command, args []string) {
				value, err := orgFlag.Value()

				if tc.expectError {
					require.Error(t, err)
					if tc.expectedError != nil {
						assert.Equal(t, tc.expectedError, err)
					}
					assert.Equal(t, tc.expectedValue, value)
				} else {
					require.NoError(t, err)
					assert.Equal(t, tc.expectedValue, value)
				}
			}
			require.NoError(t, cmd.Execute())
		})
	}
}

func TestOrgIDFlag_Properties(t *testing.T) {
	cmd := &cobra.Command{}
	NewOrgIDFlag(cmd.Flags(), true)

	// Check that the flag exists and has correct properties
	flag := cmd.Flags().Lookup("org-id")
	require.NotNil(t, flag, "org-id flag should exist")
	assert.Equal(t, orgIDFlagDesc, flag.Usage)
	assert.Contains(t, flag.Usage, "personal access tokens only")
	assert.Equal(t, "o", flag.Shorthand)
	assert.Equal(t, "", flag.DefValue) // Should have no default value
}

func TestOrgIDFlag_WithoutFreeAccount(t *testing.T) {
	cmd := &cobra.Command{}
	orgFlag := NewOrgIDFlag(cmd.Flags(), false)
	assert.Nil(t, cmd.Flags().Lookup("no-org"), "commands that need an organization have no --no-org")

	cmd.SetArgs([]string{"--org-id="})
	cmd.Run = func(cmd *cobra.Command, args []string) {
		_, err := orgFlag.Value()
		assert.Equal(t, NewInvalidUUIDFlagError("org-id", ""), err)
	}
	require.NoError(t, cmd.Execute())
}
