package app

// Shared inline OpenAPI fixtures for the P4 stateful scenario groups.
const statefulUsersSpec = `
openapi: 3.0.3
info:
  title: Stateful Users
  version: 1.0.0
paths:
  /users:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/User"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/UserInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
    delete:
      responses:
        "200":
          description: Bulk deleted
    patch:
      requestBody:
        content:
          application/json:
            schema:
              type: array
              items:
                $ref: "#/components/schemas/UserInput"
      responses:
        "200":
          description: Bulk updated
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/User"
  /users/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      operationId: getUserById
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
    put:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/UserInput"
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
    patch:
      requestBody:
        content:
          application/json:
            schema:
              type: object
          application/json-patch+json:
            schema:
              type: array
              items:
                type: object
      responses:
        "200":
          description: Patched
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
    delete:
      responses:
        "204":
          description: Deleted
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        email:
          type: string
          x-unique: true
        fullName:
          type: string
        status:
          type: string
        createdAt:
          type: string
          format: date-time
        updatedAt:
          type: string
          format: date-time
    UserInput:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        email:
          type: string
        fullName:
          type: string
        status:
          type: string
`

const subResourceUsersSpec = `
openapi: 3.0.3
info:
  title: Users and Posts
  version: 1.0.0
paths:
  /users:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/UserInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
  /users/{userId}/posts:
    parameters:
      - name: userId
        in: path
        required: true
        schema:
          type: string
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Post"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/PostInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Post"
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
    UserInput:
      type: object
      properties:
        name:
          type: string
    Post:
      type: object
      properties:
        id:
          type: string
        userId:
          type: string
        title:
          type: string
    PostInput:
      type: object
      properties:
        title:
          type: string
`

const cascadeParentsSpec = `
openapi: 3.0.3
info:
  title: Parents and Children
  version: 1.0.0
paths:
  /parents:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/ParentInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Parent"
  /parents/{parentId}:
    parameters:
      - name: parentId
        in: path
        required: true
        schema:
          type: string
    delete:
      responses:
        "204":
          description: Deleted
    put:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/ParentInput"
      responses:
        "200":
          description: Updated
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Parent"
  /parents/{parentId}/children:
    parameters:
      - name: parentId
        in: path
        required: true
        schema:
          type: string
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Child"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/ChildInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Child"
components:
  schemas:
    Parent:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
    ParentInput:
      type: object
      properties:
        name:
          type: string
    Child:
      type: object
      properties:
        id:
          type: string
        parentId:
          type: string
        title:
          type: string
    ChildInput:
      type: object
      properties:
        title:
          type: string
`

const comparisonFilterSpec = `
openapi: 3.0.3
info:
  title: Comparison Filters
  version: 1.0.0
paths:
  /orders:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Order"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/OrderInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Order"
    delete:
      responses:
        "200":
          description: Bulk deleted
components:
  schemas:
    Order:
      type: object
      properties:
        id:
          type: string
        total:
          type: number
        status:
          type: string
        amount:
          type: number
        rating:
          type: number
    OrderInput:
      type: object
      properties:
        total:
          type: number
        status:
          type: string
        amount:
          type: number
        rating:
          type: number
`

const envelopeSpec = `
openapi: 3.0.3
info:
  title: Envelope API
  version: 1.0.0
paths:
  /items:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  data:
                    type: array
                    items:
                      $ref: "#/components/schemas/Item"
                  total:
                    type: integer
components:
  schemas:
    Item:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
`

// #40
const nestedFilterSpec = `
openapi: 3.0.3
info:
  title: Nested Filters
  version: 1.0.0
paths:
  /users:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/User"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/UserInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
        profile:
          type: object
          properties:
            role:
              type: string
        address:
          type: object
          properties:
            city:
              type: string
    UserInput:
      type: object
      properties:
        profile:
          type: object
        address:
          type: object
`

const orgUsersSpec = `
openapi: 3.0.3
info:
  title: Org Users
  version: 1.0.0
paths:
  /orgs/{orgId}/users:
    parameters:
      - name: orgId
        in: path
        required: true
        schema:
          type: string
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/UserInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
  /orgs/{orgId}/users/{userId}:
    parameters:
      - name: orgId
        in: path
        required: true
        schema:
          type: string
      - name: userId
        in: path
        required: true
        schema:
          type: string
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
        orgId:
          type: string
        name:
          type: string
    UserInput:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
`

// #120
const softDeleteTagsSpec = `
openapi: 3.0.3
info:
  title: Soft Delete Tags
  version: 1.0.0
paths:
  /users:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/User"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/UserInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
  /users/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
    delete:
      responses:
        "200":
          description: Soft deleted
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        tags:
          type: array
          items:
            type: string
        deletedAt:
          type: string
    UserInput:
      type: object
      properties:
        name:
          type: string
        tags:
          type: array
          items:
            type: string
`

const departmentsSpec = `
openapi: 3.0.3
info:
  title: Departments and Employees
  version: 1.0.0
paths:
  /departments:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/DepartmentInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Department"
  /departments/{departmentId}:
    parameters:
      - name: departmentId
        in: path
        required: true
        schema:
          type: string
    delete:
      responses:
        "204":
          description: Deleted
  /departments/{departmentId}/employees:
    parameters:
      - name: departmentId
        in: path
        required: true
        schema:
          type: string
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/EmployeeInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Employee"
  /employees:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Employee"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/EmployeeInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Employee"
components:
  schemas:
    Department:
      type: object
      x-on-delete: set-null
      properties:
        id:
          type: string
        name:
          type: string
    DepartmentInput:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
    Employee:
      type: object
      properties:
        id:
          type: string
        departmentId:
          type: string
        name:
          type: string
    EmployeeInput:
      type: object
      properties:
        name:
          type: string
        departmentId:
          type: string
`

const tasksSortSpec = `
openapi: 3.0.3
info:
  title: Tasks
  version: 1.0.0
paths:
  /tasks:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Task"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/TaskInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Task"
components:
  schemas:
    Task:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        priority:
          type: integer
        createdAt:
          type: string
    TaskInput:
      type: object
      properties:
        name:
          type: string
        priority:
          type: integer
`

const productsBulkSpec = `
openapi: 3.0.3
info:
  title: Products
  version: 1.0.0
paths:
  /products:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Product"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Product"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Product"
    put:
      requestBody:
        content:
          application/json:
            schema:
              type: array
              items:
                $ref: "#/components/schemas/Product"
      responses:
        "200":
          description: Upserted
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Product"
  /products/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Product"
components:
  schemas:
    Product:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
`

// #150

const restrictParentsSpec = `
openapi: 3.0.3
info:
  title: Restrict Parents
  version: 1.0.0
paths:
  /parents:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/ParentInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Parent"
  /parents/{parentId}:
    parameters:
      - name: parentId
        in: path
        required: true
        schema:
          type: string
    delete:
      responses:
        "204":
          description: Deleted
    put:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/ParentInput"
      responses:
        "200":
          description: Updated
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Parent"
  /parents/{parentId}/children:
    parameters:
      - name: parentId
        in: path
        required: true
        schema:
          type: string
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Child"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/ChildInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Child"
components:
  schemas:
    Parent:
      type: object
      x-on-delete: restrict
      properties:
        id:
          type: string
        name:
          type: string
    ParentInput:
      type: object
      properties:
        name:
          type: string
    Child:
      type: object
      properties:
        id:
          type: string
        parentId:
          type: string
        title:
          type: string
    ChildInput:
      type: object
      properties:
        title:
          type: string
`

const nestedItemsSpec = `
openapi: 3.0.3
info:
  title: Nested Items
  version: 1.0.0
paths:
  /orders:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/OrderInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Order"
components:
  schemas:
    Order:
      type: object
      properties:
        id:
          type: string
        items:
          type: array
          items:
            $ref: "#/components/schemas/Item"
    OrderInput:
      type: object
      properties:
        items:
          type: array
          items:
            $ref: "#/components/schemas/ItemInput"
    Item:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
    ItemInput:
      type: object
      properties:
        name:
          type: string
`

const integerPKSpec = `
openapi: 3.0.3
info:
  title: Integer PK
  version: 1.0.0
paths:
  /orders:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/OrderInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Order"
components:
  schemas:
    Order:
      type: object
      properties:
        id:
          type: integer
        name:
          type: string
    OrderInput:
      type: object
      properties:
        name:
          type: string
`

const vendorExampleSpec = `
openapi: 3.0.3
info:
  title: Vendor Headers
  version: 1.0.0
paths:
  /widgets:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  status:
                    type: string
        "404":
          description: Not found
          content:
            application/json:
              examples:
                error_v1:
                  value:
                    error: missing
                    code: ERR_V1
`

const nestedProfilePatchSpec = `
openapi: 3.0.3
info:
  title: Nested Profiles
  version: 1.0.0
paths:
  /profiles:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Profile"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Profile"
  /profiles/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    patch:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Profile"
      responses:
        "200":
          description: Patched
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Profile"
components:
  schemas:
    Profile:
      type: object
      properties:
        id:
          type: string
        profile:
          type: object
          properties:
            bio:
              type: string
            city:
              type: string
`

const checkoutOverrideSpec = `
openapi: 3.0.3
info:
  title: Checkout
  version: 1.0.0
paths:
  /checkout:
    post:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  status:
                    type: string
`

const usersOrdersSpec = `
openapi: 3.0.3
info:
  title: Users and Orders
  version: 1.0.0
paths:
  /users:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/User"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/UserInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
  /orders:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Order"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/OrderInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Order"
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
    UserInput:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
    Order:
      type: object
      properties:
        id:
          type: string
        userId:
          type: string
        status:
          type: string
        total:
          type: number
    OrderInput:
      type: object
      properties:
        id:
          type: string
        userId:
          type: string
        status:
          type: string
        total:
          type: number
`

const mutationDefaultsSpec = `
openapi: 3.0.3
info:
  title: Mutation Defaults
  version: 1.0.0
paths:
  /users:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/UserInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
  /users/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        status:
          type: string
          default: active
    UserInput:
      type: object
      properties:
        name:
          type: string
        status:
          type: string
          default: active
`

const queryDefaultsSpec = `
openapi: 3.0.3
info:
  title: Query Defaults
  version: 1.0.0
paths:
  /users:
    get:
      parameters:
        - name: limit
          in: query
          schema:
            type: integer
            default: 20
        - name: status
          in: query
          schema:
            type: string
            default: active
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/User"
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        status:
          type: string
`

const compoundSortSpec = `
openapi: 3.0.3
info:
  title: Compound Sort
  version: 1.0.0
paths:
  /users:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/User"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/UserInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
        status:
          type: string
        role:
          type: string
        name:
          type: string
        createdAt:
          type: string
        created_at:
          type: string
    UserInput:
      type: object
      properties:
        id:
          type: string
        status:
          type: string
        role:
          type: string
        name:
          type: string
        created_at:
          type: string
`

const inventorySKUSpec = `
openapi: 3.0.3
info:
  title: Inventory
  version: 1.0.0
paths:
  /inventory:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/InventoryInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Inventory"
  /inventory/{sku}:
    parameters:
      - name: sku
        in: path
        required: true
        schema:
          type: string
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Inventory"
    put:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/InventoryInput"
      responses:
        "200":
          description: Updated
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Inventory"
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Inventory"
components:
  schemas:
    Inventory:
      type: object
      x-primary-key: sku
      properties:
        sku:
          type: string
        name:
          type: string
    InventoryInput:
      type: object
      x-primary-key: sku
      properties:
        sku:
          type: string
        name:
          type: string
`

const embedExpandSpec = `
openapi: 3.0.3
info:
  title: Posts and Comments
  version: 1.0.0
paths:
  /posts:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Post"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/PostInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Post"
  /posts/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Post"
  /comments:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Comment"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/CommentInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Comment"
  /comments/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Comment"
components:
  schemas:
    Post:
      type: object
      properties:
        id:
          type: string
        title:
          type: string
    PostInput:
      type: object
      properties:
        id:
          type: string
        title:
          type: string
    Comment:
      type: object
      properties:
        id:
          type: string
        postId:
          type: string
        text:
          type: string
    CommentInput:
      type: object
      properties:
        id:
          type: string
        postId:
          type: string
        text:
          type: string
`

const requiredUserSpec = `
openapi: 3.0.3
info:
  title: Required User
  version: 1.0.0
paths:
  /users:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/User"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/User"
      responses:
        "201":
          description: Created
components:
  schemas:
    User:
      type: object
      required: [id, name]
      properties:
        id:
          type: string
        name:
          type: string
`

const fixtureMacroSpec = `
openapi: 3.0.3
info:
  title: Fixture Macros
  version: 1.0.0
paths:
  /users:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/User"
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
        createdAt:
          type: string
        expiresAt:
          type: string
`

const postsStockSpec = `
openapi: 3.0.3
info:
  title: Posts Stock
  version: 1.0.0
paths:
  /posts:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/PostInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Post"
  /posts/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    patch:
      requestBody:
        content:
          application/json:
            schema:
              type: object
      responses:
        "200":
          description: Patched
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Post"
components:
  schemas:
    Post:
      type: object
      properties:
        id:
          type: string
        views:
          type: integer
        stock:
          type: integer
        tags:
          type: array
          items:
            type: string
    PostInput:
      type: object
      properties:
        id:
          type: string
        views:
          type: integer
        stock:
          type: integer
        tags:
          type: array
          items:
            type: string
`

const searchRankSpec = `
openapi: 3.0.3
info:
  title: Search Rank
  version: 1.0.0
paths:
  /items:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Item"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/ItemInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Item"
components:
  schemas:
    Item:
      type: object
      properties:
        id:
          type: string
        title:
          type: string
        body:
          type: string
        description:
          type: string
    ItemInput:
      type: object
      properties:
        id:
          type: string
        title:
          type: string
        body:
          type: string
        description:
          type: string
`

const txOrdersSpec = `
openapi: 3.0.3
info:
  title: Transaction Orders
  version: 1.0.0
paths:
  /orders:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Order"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/OrderInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Order"
components:
  schemas:
    Order:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        stock:
          type: integer
    OrderInput:
      type: object
      required: [name]
      properties:
        id:
          type: string
        name:
          type: string
        stock:
          type: integer
          minimum: 0
`

const validatedUsersSpec = `
openapi: 3.0.3
info:
  title: Validated Users
  version: 1.0.0
paths:
  /users:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/User"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/UserInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        age:
          type: integer
    UserInput:
      type: object
      required: [name]
      properties:
        name:
          type: string
        age:
          type: integer
          minimum: 0
`

const cascadeRestoreSpec = `
openapi: 3.0.3
info:
  title: Cascade Restore
  version: 1.0.0
paths:
  /parents:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/ParentInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Parent"
  /parents/{parentId}:
    parameters:
      - name: parentId
        in: path
        required: true
        schema:
          type: string
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Parent"
    delete:
      responses:
        "200":
          description: Soft deleted
  /parents/{parentId}/children:
    parameters:
      - name: parentId
        in: path
        required: true
        schema:
          type: string
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Child"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/ChildInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Child"
components:
  schemas:
    Parent:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        deletedAt:
          type: string
    ParentInput:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
    Child:
      type: object
      properties:
        id:
          type: string
        parentId:
          type: string
        title:
          type: string
        deletedAt:
          type: string
    ChildInput:
      type: object
      properties:
        title:
          type: string
`

const storesGeoSpec = `
openapi: 3.0.3
info:
  title: Stores Geo
  version: 1.0.0
paths:
  /stores:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Store"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/StoreInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Store"
components:
  schemas:
    Store:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        latitude:
          type: number
        longitude:
          type: number
    StoreInput:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        latitude:
          type: number
        longitude:
          type: number
`

const indexedCustomersSpec = `
openapi: 3.0.3
info:
  title: Indexed Customers
  version: 1.0.0
paths:
  /customers:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Customer"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/CustomerInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Customer"
components:
  schemas:
    Customer:
      type: object
      properties:
        id:
          type: string
        customerId:
          type: string
          x-index: true
        name:
          type: string
    CustomerInput:
      type: object
      properties:
        id:
          type: string
        customerId:
          type: string
        name:
          type: string
`

const categoriesTreeSpec = `
openapi: 3.0.3
info:
  title: Categories Tree
  version: 1.0.0
paths:
  /categories:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Category"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/CategoryInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Category"
components:
  schemas:
    Category:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        parentId:
          type: string
    CategoryInput:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        parentId:
          type: string
`

const circularCascadeSpec = `
openapi: 3.0.3
info:
  title: Circular Cascade
  version: 1.0.0
paths:
  /authors:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/AuthorInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Author"
  /authors/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Author"
    delete:
      responses:
        "204":
          description: Deleted
  /books:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/BookInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Book"
components:
  schemas:
    Author:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        favoriteBookId:
          type: string
    AuthorInput:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        favoriteBookId:
          type: string
    Book:
      type: object
      properties:
        id:
          type: string
        title:
          type: string
        authorId:
          type: string
    BookInput:
      type: object
      properties:
        id:
          type: string
        title:
          type: string
        authorId:
          type: string
`

const membershipUniqueSpec = `
openapi: 3.0.3
info:
  title: Membership Unique
  version: 1.0.0
paths:
  /memberships:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/MembershipInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Membership"
components:
  schemas:
    Membership:
      type: object
      x-unique-together: [["email", "orgId"]]
      properties:
        id:
          type: string
        email:
          type: string
        orgId:
          type: string
    MembershipInput:
      type: object
      properties:
        id:
          type: string
        email:
          type: string
        orgId:
          type: string
`
