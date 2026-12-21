package testing

// kind must match ^([A-Z][a-zA-Z0-9-]{0,61}[a-zA-Z0-9])$
invalidKindNameLowercase: {
	group: "badkind"
	versions: {
		"v1": {
			kinds: [{
				kind: "lowercasekind"
				schema: spec: field: string
			}]
		}
	}
}

// route name is a required field on #CustomRoute
invalidRouteNameMissing: {
	group: "missingroutename"
	versions: {
		"v1": {
			kinds: [{
				kind: "NoName"
				schema: spec: field: string
				routes: {
					"/noname": {
						"GET": {
							response: ok: bool
						}
					}
				}
			}]
		}
	}
}

// route name must match ^(get|log|read|replace|patch|delete|deletecollection|watch|connect|proxy|list|create|patch)([A-Za-z0-9]+)$
invalidRouteNameBadPrefix: {
	group: "badroute"
	versions: {
		"v1": {
			kinds: [{
				kind: "RouteKind"
				schema: spec: field: string
				routes: {
					"/broken": {
						"GET": {
							name: "badName"
							response: ok: bool
						}
					}
				}
			}]
		}
	}
}

// route method must be one of GET, POST, PUT, DELETE, PATCH, *
invalidRouteMethod: {
	group: "badmethod"
	versions: {
		"v1": {
			kinds: [{
				kind: "MethodKind"
				schema: spec: field: string
				routes: {
					"/test": {
						"INVALID": {
							operationId: "getTest"
							response: ok: bool
						}
					}
				}
			}]
		}
	}
}

// The obsolete namespaced flag is invalid.
invalidScope: {
	group: "badscope"
	versions: {
		"v1": {
			kinds: [{
				kind:       "ScopeKind"
				namespaced: "not-a-boolean"
				schema: spec: field: string
			}]
		}
	}
}

// version-level route name must also match the #CustomRoute regex
invalidVersionRouteName: {
	group: "badversionroute"
	versions: {
		"v1": {
			kinds: [{
				kind: "Vr"
				schema: spec: field: string
			}]
			routes: namespaced: {
				"/bad": {
					"POST": {
						name: "notAValidPrefix"
						response: ok: bool
					}
				}
			}
		}
	}
}

// version-level namespaced route with neither an operationId nor a name
invalidNamespacedRouteMissingName: {
	group: "badnsroute"
	versions: {
		"v1": {
			kinds: [{
				kind: "NsKind"
				schema: spec: field: string
			}]
			routes: namespaced: {
				"/noname": {
					"GET": {
						response: ok: bool
					}
				}
			}
		}
	}
}

// version-level cluster route with invalid name prefix
invalidClusterRouteBadName: {
	group: "badclusterroute"
	versions: {
		"v1": {
			kinds: [{
				kind: "ClKind"
				schema: spec: field: string
			}]
			routes: cluster: {
				"/bad": {
					"POST": {
						name: "invalidPrefix"
						response: ok: bool
					}
				}
			}
		}
	}
}

// #CustomRoute.extensions keys must match ^x-(.+)$
invalidExtensionKey: {
	group: "extapp"
	versions: {
		"v1": {
			kinds: [{
				kind: "ExtKind"
				schema: spec: field: string
				routes: {
					"/ext": {
						"GET": {
							operationId: "getExt"
							response: ok: bool
							extensions: {
								"not-x-prefixed": true
							}
						}
					}
				}
			}]
		}
	}
}

// #CustomRouteAuthz requires a resource if authz is present
invalidRouteAuthzMissingResource: {
	group: "authzapp"
	versions: {
		"v1": {
			kinds: [{
				kind: "AuthzKind"
				schema: spec: field: string
				routes: {
					"/authz": {
						"GET": {
							operationId: "getAuthz"
							response: ok: bool
							authz: {
								verb: "get"
							}
						}
					}
				}
			}]
		}
	}
}

// #CustomRouteAuthz.verb must be a kubernetes verb
invalidRouteAuthzVerb: {
	group: "authzapp"
	versions: {
		"v1": {
			kinds: [{
				kind: "AuthzKind"
				schema: spec: field: string
				routes: {
					"/authz": {
						"GET": {
							operationId: "getAuthz"
							response: ok: bool
							authz: {
								resource: "authzkinds"
								verb:     "read"
							}
						}
					}
				}
			}]
		}
	}
}

// #AdditionalPrinterColumns requires name, type, and jsonPath
invalidPrinterColumnMissingFields: {
	group: "printerapp"
	versions: {
		"v1": {
			kinds: [{
				kind: "PrintKind"
				schema: spec: field: string
				additionalPrinterColumns: [{
					name: "col"
				}]
			}]
		}
	}
}

// Manifest with no versions (empty map triggers list.Sort on empty _allVersions)
invalidEmptyVersions: {
	group: "noversions"
	versions: {}
}

// #Role.title must be non-empty (string & !="")
invalidRoleEmptyTitle: {
	group: "roleapp"
	versions: {
		"v1": {
			kinds: [{
				kind: "RoleKind"
				schema: spec: field: string
			}]
		}
	}
	roles: {
		"role-app:reader": {
			title: ""
			kinds: [{
				kind: "RoleKind"
			}]
		}
	}
}

// pluralName must match ^([A-Z][a-zA-Z0-9-]{0,61}[a-zA-Z])$ if explicitly set
invalidPluralName: {
	group: "pluralapp"
	versions: {
		"v1": {
			kinds: [{
				kind:       "PluralKind"
				pluralName: "lowercase-bad!"
				schema: spec: field: string
			}]
		}
	}
}

// #RoleKind.kind must be a plain kind name, not a subresource
invalidRoleKindSubresource: {
	group: "roleapp"
	versions: {
		"v1": {
			kinds: [{
				kind: "RoleKind"
				schema: spec: field: string
			}]
		}
	}
	roles: {
		"role-app:writer": {
			title: "Status Writer"
			kinds: [{
				kind: "RoleKind/status"
				verbs: ["update"]
			}]
		}
	}
}
