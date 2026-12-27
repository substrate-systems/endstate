## ADDED Requirements

### Requirement: A skip holds the app under its package names

Endstate SHALL hold every row named by a skip. Its names are its declared packages, the install chosen here, and system packages that lead to that install. A match in a module alone adds no name.

#### Scenario: Two rows reach the same package through exact relations

- **WHEN** a skip holds one row and both reach the package through exact relations
- **THEN** both stay out

#### Scenario: Another app still needs the same package

- **WHEN** a skip holds one row and a different app still needs the same package
- **THEN** the named row stays out and Endstate says once why the package stays

#### Scenario: The chosen replacement is the held app's install

- **WHEN** another app's chosen replacement is the install of a held app
- **THEN** neither installs and Endstate says once how to change the choices

#### Scenario: A skip reaches no row

- **WHEN** no row has the name
- **THEN** Endstate says once that the choice leaves out nothing

#### Scenario: A module elsewhere in the catalogue is broken

- **WHEN** a choices file has a skip and one module of the catalogue cannot be read
- **THEN** the setup runs and the skip holds every name that the rest of the catalogue gives
