import SwiftUI

/// Renders a template Tabler SVG icon generated into `Assets.xcassets/Icons/`.
public struct LuviaIcon: View {
    private let name: String
    private let size: CGFloat
    private let accessibilityLabel: String?

    public init(_ name: String, size: CGFloat = 20, label: String? = nil) {
        self.name = name
        self.size = size
        self.accessibilityLabel = label
    }

    public var body: some View {
        let image = Image("Icons/\(name)")
            .renderingMode(.template)
            .resizable()
            .aspectRatio(contentMode: .fit)
            .frame(width: size, height: size)

        if let accessibilityLabel, !accessibilityLabel.isEmpty {
            image.accessibilityLabel(Text(accessibilityLabel))
        } else {
            image.accessibilityHidden(true)
        }
    }
}

/// Pure text segmented switch with a sliding `Drop` indicator beneath the active item.
public struct WordSwitch<Selection: Hashable & Sendable>: View {
    public struct Option: Identifiable, Sendable {
        public let id: Selection
        public let title: String
        public let count: Int?

        public init(id: Selection, title: String, count: Int? = nil) {
            self.id = id
            self.title = title
            self.count = count
        }
    }

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Namespace private var dropSpace

    private let options: [Option]
    @Binding private var selection: Selection
    private let onPicture: Bool

    public init(options: [Option], selection: Binding<Selection>, onPicture: Bool = false) {
        self.options = options
        self._selection = selection
        self.onPicture = onPicture
    }

    public var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 22) {
                ForEach(options) { option in
                    let isSelected = option.id == selection
                    Button {
                        if reduceMotion {
                            selection = option.id
                        } else {
                            withAnimation(LuviaMotion.water) {
                                selection = option.id
                            }
                        }
                    } label: {
                        VStack(spacing: 6) {
                            HStack(spacing: 5) {
                                Text(option.title)
                                    .font(LuviaFonts.body(size: 16, weight: isSelected ? .semibold : .medium))
                                if let count = option.count {
                                    Text("\(count)")
                                        .font(LuviaFonts.body(size: 13, weight: .medium))
                                        .monospacedDigit()
                                        .opacity(isSelected ? 0.8 : 0.52)
                                }
                            }
                            .foregroundStyle(foreground(isSelected: isSelected))

                            ZStack {
                                if isSelected {
                                    DropShape(phase: 0)
                                        .fill(onPicture ? LuviaPalette.pictureMark : LuviaPalette.accent)
                                        .frame(width: 10, height: 7)
                                        .matchedGeometryEffect(id: "active-drop", in: dropSpace)
                                } else {
                                    Color.clear.frame(width: 10, height: 7)
                                }
                            }
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(isSelected ? .isSelected : [])
                }
            }
            .padding(.vertical, 4)
        }
    }

    private func foreground(isSelected: Bool) -> Color {
        let base = onPicture ? LuviaPalette.onPicture : LuviaPalette.ink
        return isSelected ? base : base.opacity(0.6)
    }
}

/// Subtle corner badge on artwork for resolution or update count.
public struct ArtworkBadge: View {
    private let text: String
    private let emphasized: Bool

    public init(_ text: String, emphasized: Bool = false) {
        self.text = text
        self.emphasized = emphasized
    }

    public var body: some View {
        Text(text)
            .font(LuviaFonts.body(size: 11, weight: .semibold))
            .monospacedDigit()
            .foregroundStyle(emphasized ? LuviaPalette.pictureMarkOn : LuviaPalette.onPicture)
            .padding(.horizontal, 7)
            .padding(.vertical, 3)
            .background {
                CircularRoundedRect(radius: LuviaMetrics.badgeRadius)
                    .fill(emphasized ? LuviaPalette.pictureMark : LuviaPalette.pictureGlass)
            }
    }
}

/// Quiet centered status message for empty or error states with an optional retry action.
public struct StateNotice: View {
    private let icon: String
    private let title: String
    private let message: String?
    private let actionTitle: String?
    private let action: (() -> Void)?

    public init(
        icon: String = "info-circle",
        title: String,
        message: String? = nil,
        actionTitle: String? = nil,
        action: (() -> Void)? = nil
    ) {
        self.icon = icon
        self.title = title
        self.message = message
        self.actionTitle = actionTitle
        self.action = action
    }

    public var body: some View {
        VStack(spacing: 14) {
            LuviaIcon(icon, size: 28)
                .foregroundStyle(LuviaPalette.ink.opacity(0.55))

            Text(title)
                .font(LuviaFonts.display(size: 20, weight: .semibold))
                .foregroundStyle(LuviaPalette.ink)
                .multilineTextAlignment(.center)

            if let message, !message.isEmpty {
                Text(message)
                    .font(LuviaFonts.body(size: 14, weight: .regular))
                    .foregroundStyle(LuviaPalette.ink.opacity(0.68))
                    .multilineTextAlignment(.center)
                    .frame(maxWidth: 360)
            }

            if let actionTitle, let action {
                Button(action: action) {
                    Text(actionTitle)
                        .font(LuviaFonts.body(size: 14, weight: .semibold))
                        .foregroundStyle(LuviaPalette.inkOn)
                        .padding(.horizontal, 20)
                        .padding(.vertical, 10)
                        .background {
                            CircularRoundedRect(radius: 999)
                                .fill(LuviaPalette.ink)
                        }
                }
                .buttonStyle(.plain)
                .padding(.top, 4)
            }
        }
        .padding(32)
        .frame(maxWidth: .infinity)
    }
}
