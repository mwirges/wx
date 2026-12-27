import SwiftUI

/// Sculpted frosted capsule location input with GPS button, Favorite star toggle, and Favorites/Recents menu.
struct LocationBarView: View {
    @EnvironmentObject var store: WeatherStore
    var isHUD: Bool = false
    var onSubmit: (() -> Void)? = nil
    @FocusState private var isSearchFocused: Bool

    private var isCurrentFavorite: Bool {
        store.isFavorite(store.locationInput)
    }

    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: "magnifyingglass")
                .font(.system(size: isHUD ? 10.5 : 11, weight: .semibold))
                .foregroundStyle(WxGlassTheme.cyan)

            TextField(
                "Location",
                text: $store.locationInput,
                prompt: Text("City, ST or ZIP").foregroundStyle(WxGlassTheme.textMuted)
            )
                .textFieldStyle(.plain)
                .focused($isSearchFocused)
                .accessibilityIdentifier("wx.location")
                .accessibilityLabel("Location search")
                .font(.system(size: isHUD ? 11.5 : 12, weight: .medium, design: .rounded))
                .foregroundStyle(WxGlassTheme.textPrimary)
                .onSubmit {
                    if let onSubmit {
                        onSubmit()
                    } else {
                        Task { await store.applyLocationAndUnits() }
                    }
                }

            if !store.locationInput.isEmpty {
                Button {
                    store.locationInput = ""
                } label: {
                    Image(systemName: "xmark.circle.fill")
                        .font(.system(size: 11))
                        .foregroundStyle(WxGlassTheme.textMuted)
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Clear search")
                .help("Clear search")
            }

            Button {
                store.toggleFavorite(store.locationInput)
            } label: {
                Image(systemName: isCurrentFavorite ? "star.fill" : "star")
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(isCurrentFavorite ? WxGlassTheme.gold : WxGlassTheme.textMuted)
            }
            .buttonStyle(.plain)
            .disabled(store.locationInput.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            .accessibilityLabel(isCurrentFavorite ? "Remove from Favorites" : "Add to Favorites")
            .help(isCurrentFavorite ? "Remove from Favorites" : "Add current location to Favorites")

            Button {
                store.useCurrentLocation()
            } label: {
                if store.isLocating {
                    ProgressView()
                        .controlSize(.mini)
                } else {
                    Image(systemName: "location.fill")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(WxGlassTheme.cyan)
                }
            }
            .buttonStyle(.plain)
            .disabled(store.isLocating)
            .accessibilityIdentifier("wx.use-current-location")
            .accessibilityLabel("Use Current Location")
            .help("Acquire current location via CoreLocation")

            LocationsDropdownMenu()
        }
        .padding(.horizontal, 10)
        .padding(.vertical, isHUD ? 5.5 : 6.5)
        .wxFrostedCapsule(accent: WxGlassTheme.cyan)
        .onReceive(NotificationCenter.default.publisher(for: .wxFocusLocationSearch)) { _ in
            isSearchFocused = true
        }
    }
}

/// Dedicated search input for the Phase 3 split desk toolbar.
/// Keeps its own query state separate from the currently displayed location.
struct DeskLocationSearchField: View {
    @EnvironmentObject var store: WeatherStore
    @State private var query: String = ""
    @FocusState private var isSearchFocused: Bool

    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: "magnifyingglass")
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(WxGlassTheme.textMuted)

            TextField(
                "Search",
                text: $query,
                prompt: Text("City, ST or ZIP").foregroundStyle(WxGlassTheme.textMuted)
            )
            .textFieldStyle(.plain)
            .focused($isSearchFocused)
            .accessibilityIdentifier("wx.location")
            .accessibilityLabel("Location search")
            .font(.system(size: 11.5, weight: .medium))
            .foregroundStyle(WxGlassTheme.textPrimary)
            .onSubmit {
                let trimmed = query.trimmingCharacters(in: .whitespacesAndNewlines)
                guard !trimmed.isEmpty else { return }
                store.locationInput = trimmed
                query = ""
                Task { await store.applyLocationAndUnits() }
            }

            if !query.isEmpty {
                Button {
                    query = ""
                } label: {
                    Image(systemName: "xmark.circle.fill")
                        .font(.system(size: 11))
                        .foregroundStyle(WxGlassTheme.textMuted)
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Clear search")
                .help("Clear search")
            }

            LocationsDropdownMenu()
        }
        .padding(.horizontal, 10)
        .frame(minHeight: 28)
        .background(WxGlassTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 8, style: .continuous)
                .strokeBorder(WxGlassTheme.surfaceDivider, lineWidth: 1)
        )
        .onReceive(NotificationCenter.default.publisher(for: .wxFocusLocationSearch)) { _ in
            isSearchFocused = true
        }
    }
}

/// Dropdown menu showing Favorite Locations, Recent History, and GPS trigger.
struct LocationsDropdownMenu: View {
    @EnvironmentObject var store: WeatherStore

    var body: some View {
        Menu {
            Button {
                store.useCurrentLocation()
            } label: {
                Label("Use Current Location", systemImage: "location.fill")
            }

            if !store.favorites.isEmpty {
                Section("FAVORITES") {
                    ForEach(store.favorites) { fav in
                        Button {
                            store.selectLocation(fav.value)
                        } label: {
                            if store.locationInput.caseInsensitiveCompare(fav.value) == .orderedSame ||
                               store.locationInput.caseInsensitiveCompare(fav.name) == .orderedSame {
                                Text("✓ ★ \(fav.name) (\(fav.value))")
                            } else {
                                Text("★ \(fav.name) (\(fav.value))")
                            }
                        }
                    }
                }
            }

            if !store.recentLocations.isEmpty {
                Section("RECENT LOCATIONS") {
                    ForEach(store.recentLocations, id: \.self) { recent in
                        Button {
                            store.selectLocation(recent)
                        } label: {
                            if store.locationInput.caseInsensitiveCompare(recent) == .orderedSame {
                                Text("✓ \(recent)")
                            } else {
                                Text(recent)
                            }
                        }
                    }
                    Divider()
                    Button(role: .destructive) {
                        store.clearRecents()
                    } label: {
                        Label("Clear Recent Locations", systemImage: "trash")
                    }
                }
            }
        } label: {
            Image(systemName: "chevron.down.circle.fill")
                .font(.system(size: 11.5))
                .foregroundStyle(WxGlassTheme.textSecondary)
        }
        .menuStyle(.borderlessButton)
        .fixedSize()
        .accessibilityIdentifier("wx.locations-menu")
        .accessibilityLabel("Favorite and Recent Locations")
        .help("Favorite and Recent Locations")
    }
}

/// Horizontal quick-switch capsule chips for favorite locations.
struct FavoritesQuickBarView: View {
    @EnvironmentObject var store: WeatherStore

    var body: some View {
        if !store.favorites.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    ForEach(store.favorites) { fav in
                        let isSelected = store.locationInput.caseInsensitiveCompare(fav.value) == .orderedSame ||
                                         store.locationInput.caseInsensitiveCompare(fav.name) == .orderedSame
                        Button {
                            store.selectLocation(fav.value)
                        } label: {
                            HStack(spacing: 4) {
                                Image(systemName: "star.fill")
                                    .font(.system(size: 11))
                                    .foregroundStyle(WxGlassTheme.gold)
                                Text(fav.name)
                                    .font(.system(size: 11, weight: isSelected ? .bold : .semibold))
                            }
                            .padding(.horizontal, 9)
                            .frame(minHeight: 26)
                            .background(
                                isSelected ? WxGlassTheme.waitingFill : WxGlassTheme.surfaceGrouped,
                                in: Capsule()
                            )
                            .overlay(
                                Capsule()
                                    .strokeBorder(
                                        isSelected ? WxGlassTheme.gold.opacity(0.65) : WxGlassTheme.surfaceDivider,
                                        lineWidth: 1
                                    )
                            )
                            .foregroundStyle(isSelected ? WxGlassTheme.textPrimary : WxGlassTheme.textSecondary)
                        }
                        .buttonStyle(.plain)
                        .contextMenu {
                            Button("Switch to \(fav.name)") {
                                store.selectLocation(fav.value)
                            }
                            Button("Set as Default Location") {
                                Task {
                                    store.locationInput = fav.value
                                    await store.applyLocationAndUnits(persistDefaultLocation: true)
                                }
                            }
                            Divider()
                            Button("Remove Favorite", role: .destructive) {
                                store.removeFavorite(fav.name)
                            }
                        }
                    }
                }
                .padding(.vertical, 2)
            }
        }
    }
}
